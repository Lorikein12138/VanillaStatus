package jsonrpc

import (
	"context"
	"sort"
	"strconv"
	"time"

	"github.com/komari-monitor/komari/database/models"
	"github.com/komari-monitor/komari/database/tasks"
	"github.com/komari-monitor/komari/internal/metricstore"
	"github.com/komari-monitor/komari/internal/visibility"
	"github.com/komari-monitor/komari/pkg/metric"
)

func (view monitoring) pingTasks() ([]models.PingTask, error) {
	if !view.AllowsAny("latency", "loss") {
		return []models.PingTask{}, nil
	}
	all, err := tasks.GetAllPingTasks()
	if err != nil || view.Admin {
		return all, err
	}
	return view.nodes.PingTasks(all), nil
}

func (view monitoring) projectLatestPing(uuid string, pingTasks []models.PingTask, stats map[string]pingStat) map[string]visibility.Object {
	out := make(map[string]visibility.Object)
	for _, task := range pingTasks {
		if !task.AppliesToClient(uuid) {
			continue
		}
		id := strconv.FormatUint(uint64(task.Id), 10)
		stat, ok := stats[id]
		if !ok || (!view.Allows("loss") && stat.Latest < 0) {
			continue
		}
		item := visibility.Object{"name": task.Name}
		if view.Allows("latency") && (view.Allows("loss") || stat.Latest >= 0) {
			item["latest"], item["avg"], item["tail"], item["min"], item["max"] = stat.Latest, stat.Avg, stat.Tail, stat.Min, stat.Max
		}
		if view.Allows("loss") {
			item["loss"] = stat.Loss
		}
		out[id] = item
	}
	return out
}

func (view monitoring) latestLatencyStats(ctx context.Context, uuid string, pingTasks []models.PingTask, end time.Time) map[string]pingStat {
	assigned := assignedPingTasks(uuid, pingTasks)
	if len(assigned) == 0 {
		return nil
	}
	// Reuse the successful-sample projection before computing any summary.
	// The legacy cache uses the last sample in each bucket, including failures.
	records, err := view.queryPing(ctx, uuid, -1, end.Add(-time.Hour), end)
	if err != nil {
		return nil
	}
	return summarizeNodePingStats(assigned, records)
}

type pingSample struct {
	entity string
	task   string
	time   time.Time
	value  float64
	count  int
}

func restrictedPingSamples(ctx context.Context, ids []string, name string, start, end time.Time, filter map[string]string, maxPoints int) ([]pingSample, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	aggregation := metric.AggAvg
	if name == metricstore.MetricPingLatency {
		// A positive maximum is computed entirely from a successful sample,
		// even when a retained bucket also contains failed measurements.
		aggregation = metric.AggMax
	}
	loaded, err := metricstore.QueryMetrics(ctx, metricstore.MetricsQuery{
		Store: metricstore.GetStore(), Mode: metricstore.QuerySeries, Source: metricstore.SourceAuto,
		Entities: metricstore.EntityScope{IDs: ids},
		Specs:    []metricstore.MetricSpec{{Name: name, Aggregations: []metric.Aggregation{aggregation}, MaxPoints: maxPoints}},
		Start:    start, End: end, Tags: filter, OmitLabels: true, Order: metric.OrderAsc,
		Grouping: metricstore.GroupSeries, Rounding: metricstore.RoundCeil, AllowMissing: true,
	})
	if err != nil {
		return nil, err
	}
	out := make([]pingSample, 0, len(loaded.Raw[name])+len(loaded.Values[name][aggregation]))
	if loaded.IsRaw {
		for _, point := range loaded.Raw[name] {
			if point.Value >= 0 {
				out = append(out, pingSample{entity: point.EntityID, task: point.Tags["task_id"], time: point.Timestamp.UTC(), value: point.Value, count: 1})
			}
		}
		return out, nil
	}
	for _, point := range loaded.Values[name][aggregation] {
		if point.Count > 0 && point.Value >= 0 {
			out = append(out, pingSample{entity: point.EntityID, task: point.Tags["task_id"], time: point.Bucket.UTC(), value: point.Value, count: point.Count})
		}
	}
	return out, nil
}

func (view monitoring) queryPing(ctx context.Context, uuid string, taskID int, start, end time.Time) ([]models.PingRecord, error) {
	if view.Admin {
		return metricstore.GetPingRecords(ctx, uuid, taskID, start, end)
	}
	if !view.Allows("latency") || len(view.nodes) == 0 {
		return nil, nil
	}
	if view.Allows("loss") {
		return metricstore.GetPingRecords(ctx, uuid, taskID, start, end, view.nodes.IDs())
	}
	ids := view.nodes.IDs()
	if uuid != "" {
		ids = []string{uuid}
	}
	tags := map[string]string{}
	if taskID >= 0 {
		tags["task_id"] = strconv.Itoa(taskID)
	}
	points, err := restrictedPingSamples(ctx, ids, metricstore.MetricPingLatency, start, end, tags, 4000)
	if err != nil {
		return nil, err
	}
	out := make([]models.PingRecord, 0, len(points))
	for _, point := range points {
		id, err := strconv.ParseUint(point.task, 10, 64)
		if err != nil {
			continue
		}
		out = append(out, models.PingRecord{TaskId: uint(id), Client: point.entity, Time: point.time, Value: int(point.value)})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Time.After(out[j].Time) })
	return out, nil
}

type pingLossSummary struct {
	weighted float64
	count    int
}

func (s pingLossSummary) percent() float64 {
	if s.count == 0 {
		return 0
	}
	return s.weighted * 100 / float64(s.count)
}

func includeLoss[K comparable](summaries map[K]pingLossSummary, key K, sample pingSample) {
	sum := summaries[key]
	sum.count += sample.count
	sum.weighted += sample.value * float64(sample.count)
	summaries[key] = sum
}

type pingLossEntityTask struct {
	entity string
	task   string
}

func lossSamples(ctx context.Context, ids []string, assigned map[string]models.PingTask, required map[string]bool, start, end time.Time, maxPoints int) ([]pingSample, error) {
	points, err := restrictedPingSamples(ctx, ids, metricstore.MetricPingLoss, start, end, nil, maxPoints)
	if err != nil {
		return nil, err
	}
	out := points[:0]
	for _, point := range points {
		if len(required) > 0 && !required[point.task] {
			continue
		}
		if task, ok := assigned[point.task]; ok && task.AppliesToClient(point.entity) {
			out = append(out, point)
		}
	}
	return out, nil
}

func lossHistory(ctx context.Context, ids []string, assigned map[uint]models.PingTask, uuid string, taskID, maxCount int, start, end time.Time, common bool, out visibility.Object) (visibility.Object, error) {
	byID := make(map[string]models.PingTask, len(assigned))
	for id, task := range assigned {
		byID[strconv.FormatUint(uint64(id), 10)] = task
	}
	var filter map[string]bool
	if taskID >= 0 {
		filter = map[string]bool{strconv.Itoa(taskID): true}
	}
	points, err := lossSamples(ctx, ids, byID, filter, start, end, 4000)
	if err != nil {
		return nil, err
	}
	byClient, byTask := make(map[string]pingLossSummary), make(map[string]pingLossSummary)
	for _, sample := range points {
		includeLoss(byClient, sample.entity, sample)
		includeLoss(byTask, sample.task, sample)
	}
	sort.Slice(points, func(i, j int) bool {
		if common {
			return points[i].time.Before(points[j].time)
		}
		return points[i].time.After(points[j].time)
	})
	if maxCount > 0 && len(points) > maxCount {
		points = sampleEvenly(points, maxCount)
	}
	records := make([]visibility.Object, 0, len(points))
	for _, sample := range points {
		records = append(records, visibility.Object{
			"client": sample.entity, "task_id": byID[sample.task].Id, "time": sample.time, "loss": sample.value * 100,
		})
	}
	out["count"], out["records"] = len(records), records
	if len(byClient) > 0 {
		basic := make([]visibility.Object, 0, len(byClient))
		for id, summary := range byClient {
			basic = append(basic, visibility.Object{"client": id, "loss": summary.percent()})
		}
		out["basic_info"] = basic
	}
	if common || uuid != "" || taskID >= 0 {
		items := make([]visibility.Object, 0, len(assigned))
		for id, task := range byID {
			if len(filter) > 0 && !filter[id] || uuid != "" && !task.AppliesToClient(uuid) {
				continue
			}
			item := pingTaskInfo(task)
			if summary, ok := byTask[id]; ok {
				item["loss"] = summary.percent()
			}
			if uuid == "" && taskID >= 0 {
				item["clients"] = task.Clients
			}
			items = append(items, item)
		}
		sort.Slice(items, func(i, j int) bool {
			a, b := assigned[items[i]["id"].(uint)], assigned[items[j]["id"].(uint)]
			if a.Weight != b.Weight {
				return a.Weight < b.Weight
			}
			return a.Id < b.Id
		})
		if common || len(items) > 0 {
			out["tasks"] = items
		}
	}
	return out, nil
}

func pingTaskInfo(task models.PingTask) visibility.Object {
	return visibility.Object{"id": task.Id, "name": task.Name, "type": task.Type, "interval": task.Interval, "default_on": task.DefaultOn}
}

func (view monitoring) pingHistory(ctx context.Context, uuid string, taskID, maxCount int, start, end time.Time, common bool) (visibility.Object, error) {
	out := visibility.Object{"count": 0, "records": []visibility.Object{}}
	if common {
		out["from"], out["to"], out["tasks"] = start.UTC(), end.UTC(), []visibility.Object{}
	}
	if !view.AllowsAny("latency", "loss") || uuid != "" && !view.includes(uuid) {
		return out, nil
	}
	pingTasks, err := view.pingTasks()
	if err != nil {
		return nil, err
	}
	assigned := make(map[uint]models.PingTask, len(pingTasks))
	for _, task := range pingTasks {
		assigned[task.Id] = task
	}
	if !view.Allows("latency") {
		ids := view.nodes.IDs()
		if uuid != "" {
			ids = []string{uuid}
		}
		return lossHistory(ctx, ids, assigned, uuid, taskID, maxCount, start, end, common, out)
	}
	recs, err := view.queryPing(ctx, uuid, taskID, start, end)
	if err != nil {
		return nil, err
	}
	if !view.Admin {
		filtered := recs[:0]
		for _, record := range recs {
			if task, ok := assigned[record.TaskId]; ok && task.AppliesToClient(record.Client) {
				filtered = append(filtered, record)
			}
		}
		recs = filtered
	}

	display := tasks.SamplePingRecordsByTask(recs, maxCount)
	records := make([]visibility.Object, 0, len(display))
	for _, rec := range display {
		item := visibility.Object{"time": rec.Time.UTC()}
		if rec.Client != "" {
			item["client"] = rec.Client
		}
		if rec.TaskId != 0 {
			item["task_id"] = rec.TaskId
		}
		item["value"] = rec.Value
		records = append(records, item)
	}
	if common {
		sort.Slice(records, func(i, j int) bool { return records[i]["time"].(time.Time).Before(records[j]["time"].(time.Time)) })
	}
	out["count"], out["records"] = len(records), records
	summary := tasks.SummarizePingRecords(recs)
	if len(summary.Clients) > 0 {
		items := make([]visibility.Object, 0, len(summary.Clients))
		for client, stats := range summary.Clients {
			item := visibility.Object{"client": client}
			if view.Allows("loss") {
				item["loss"] = stats.LossPercent
			}
			if view.Allows("latency") && (stats.Total > stats.Loss || view.Allows("loss")) {
				item["min"], item["max"] = stats.Min, stats.Max
			}
			items = append(items, item)
		}
		out["basic_info"] = items
	}

	if common || uuid != "" || taskID != -1 {
		items := make([]visibility.Object, 0, len(pingTasks))
		for _, task := range pingTasks {
			if taskID != -1 && task.Id != uint(taskID) || uuid != "" && !task.AppliesToClient(uuid) {
				continue
			}
			st := summary.Tasks[task.Id]
			item := pingTaskInfo(task)
			if view.Allows("latency") && (st.Valid > 0 || view.Allows("loss")) {
				item["min"], item["max"], item["avg"] = st.Min, st.Max, st.Avg
				if common {
					latest := st.Latest
					if st.Total == 0 {
						latest = -1
					}
					item["latest"], item["p50"], item["p99"], item["p99_p50_ratio"] = latest, st.P50, st.P99, st.P99P50Ratio
				}
			}
			if view.Allows("loss") {
				item["loss"] = st.LossPercent
				if view.Allows("latency") {
					item["total"] = st.Total
				}
			}
			if uuid == "" && taskID != -1 {
				item["clients"] = task.Clients
			}
			items = append(items, item)
		}
		if common || len(items) > 0 {
			out["tasks"] = items
		}
	}
	return out, nil
}
