package jsonrpc

import (
	"context"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/komari-monitor/komari/database/clients"
	"github.com/komari-monitor/komari/database/models"
	"github.com/komari-monitor/komari/database/records"
	"github.com/komari-monitor/komari/database/tasks"
	"github.com/komari-monitor/komari/internal/metricstore"
	"github.com/komari-monitor/komari/internal/visibility"
	"github.com/komari-monitor/komari/pkg/rpc"
)

var metricVisibilityFields = map[string][]string{
	metricstore.MetricCPU: {"cpu"}, metricstore.MetricGPU: {"gpu"}, metricstore.MetricGPUDeviceUsage: {"gpu"},
	metricstore.MetricGPUMem: {"gpu"}, metricstore.MetricGPUMemTotal: {"gpu", "hardware"}, metricstore.MetricGPUTemp: {"temperature"},
	metricstore.MetricRAM: {"memory"}, metricstore.MetricSwap: {"swap"}, metricstore.MetricLoad: {"load"},
	metricstore.MetricDisk: {"disk"}, metricstore.MetricNetIn: {"net_down"}, metricstore.MetricNetOut: {"net_up"},
	metricstore.MetricNetTotalUp: {"net_total_up"}, metricstore.MetricNetTotalDown: {"net_total_down"},
	metricstore.MetricTrafficUp: {"net_total_up"}, metricstore.MetricTrafficDown: {"net_total_down"},
	metricstore.MetricProcess: {"process"}, metricstore.MetricConnections: {"connections"}, metricstore.MetricConnectionsUDP: {"connections"},
	metricstore.MetricPingLatency: {"latency"}, metricstore.MetricPingLoss: {"loss"},
}

var loadMetrics = map[string][]string{
	"cpu": {metricstore.MetricCPU}, "gpu": {metricstore.MetricGPU}, "ram": {metricstore.MetricRAM},
	"swap": {metricstore.MetricSwap}, "load": {metricstore.MetricLoad}, "disk": {metricstore.MetricDisk},
	"network": {metricstore.MetricNetIn, metricstore.MetricNetOut, metricstore.MetricNetTotalUp, metricstore.MetricNetTotalDown},
	"process": {metricstore.MetricProcess}, "connections": {metricstore.MetricConnections, metricstore.MetricConnectionsUDP},
}

func (view monitoring) metricAllowed(name string) bool {
	if view.Admin {
		return true
	}
	fields := metricVisibilityFields[name]
	for _, field := range fields {
		if !view.Allows(field) {
			return false
		}
	}
	return len(fields) > 0
}

func (view monitoring) queryLoad(ctx context.Context, uuid, loadType string, start, end time.Time, maxPoints int) ([]models.Record, error) {
	opts := records.RecordQueryOptions{MaxPoints: maxPoints}
	if view.Admin {
		opts.MetricNames = records.LoadTypeMetricNames(loadType)
		return records.QueryRecords(ctx, uuid, start, end, opts)
	}
	candidates := loadMetrics[loadType]
	if loadType == "" || loadType == "all" {
		for _, names := range loadMetrics {
			candidates = append(candidates, names...)
		}
		candidates = append(candidates, metricstore.MetricTrafficUp, metricstore.MetricTrafficDown)
	}
	for _, name := range candidates {
		if view.metricAllowed(name) {
			opts.MetricNames = append(opts.MetricNames, name)
		}
	}
	if len(opts.MetricNames) == 0 || len(view.nodes) == 0 {
		return []models.Record{}, nil
	}
	if uuid == "" {
		opts.EntityIDs = view.nodes.IDs()
	}
	return records.QueryRecords(ctx, uuid, start, end, opts)
}

func (view monitoring) queryGPU(ctx context.Context, uuid string, start, end time.Time) ([]models.GPURecord, error) {
	if view.Admin {
		return records.QueryGPURecords(ctx, uuid, start, end)
	}
	var selected []string
	for _, name := range []string{metricstore.MetricGPUDeviceUsage, metricstore.MetricGPUMem, metricstore.MetricGPUMemTotal, metricstore.MetricGPUTemp} {
		if view.metricAllowed(name) {
			selected = append(selected, name)
		}
	}
	if len(selected) == 0 {
		return []models.GPURecord{}, nil
	}
	return metricstore.GetGPURecordsByClientAndTime(ctx, uuid, start, end, selected...)
}

func (view monitoring) metricEntityIDs(requested []string) ([]string, *rpc.JsonRpcError) {
	if !view.Admin {
		if len(requested) == 0 {
			return view.nodes.IDs(), nil
		}
		allowed := make([]string, 0, len(requested))
		for _, id := range requested {
			if view.includes(id) {
				allowed = append(allowed, id)
			}
		}
		return allowed, nil
	}
	if len(requested) > 0 {
		return requested, nil
	}
	all, err := clients.GetAllClientBasicInfo()
	if err != nil {
		return nil, rpc.MakeError(rpc.InternalError, "Failed to read nodes", nil)
	}
	out := make([]string, 0, len(all))
	for _, node := range all {
		out = append(out, node.UUID)
	}
	return out, nil
}

func (view monitoring) publicMetricTags(name string, tags map[string]string) map[string]string {
	out := make(map[string]string)
	for key, value := range tags {
		switch {
		case strings.HasPrefix(name, "gpu.") && (key == "device_index" || key == "device_name" && view.Allows("hardware")):
			out[key] = value
		case strings.HasPrefix(name, "ping.") && key == "task_id":
			out[key] = value
		}
	}
	return out
}

func (view monitoring) allowsMetricTags(name string, tags map[string]string) bool {
	return view.Admin || len(tags) == len(view.publicMetricTags(name, tags))
}

func (view monitoring) metricPingTasks() (map[string]models.PingTask, *rpc.JsonRpcError) {
	items, err := view.pingTasks()
	if err != nil {
		return nil, rpc.MakeError(rpc.InternalError, "Failed to fetch ping tasks: "+err.Error(), nil)
	}
	out := make(map[string]models.PingTask, len(items))
	for _, task := range items {
		out[strconv.FormatUint(uint64(task.Id), 10)] = task
	}
	return out, nil
}

func (view monitoring) latencyOnlySeries(ctx context.Context, ids []string, assigned map[string]models.PingTask, params publicMetricQueryParams, start, end time.Time) ([]publicMetricSeries, *rpc.JsonRpcError) {
	name := metricstore.MetricPingLatency
	maxPoints, err := resolveMetricMaxPoints(name, params)
	if err != nil {
		return nil, rpc.MakeError(rpc.InvalidParams, err.Error(), nil)
	}
	points, err := restrictedPingSamples(ctx, ids, name, start, end, params.Tags, maxPoints)
	if err != nil {
		return nil, metricQueryRPCError(err)
	}
	base := publicMetricSeries{MetricKey: name, Type: "gauge", Unit: "ms", MaxPoints: maxPoints, Points: []publicMetricPoint{}}
	for _, point := range points {
		task, ok := assigned[point.task]
		if !ok || !task.AppliesToClient(point.entity) {
			continue
		}
		base.Points = append(base.Points, publicMetricPoint{
			entityID: point.entity, Time: point.time, Value: publicMetricValue(point.value),
			Tags: map[string]string{"task_id": point.task},
		})
	}
	out := make([]publicMetricSeries, 0)
	for _, series := range splitPublicMetricSeries(base) {
		if series.EntityID == "" {
			continue
		}
		series.Downsampled = len(series.Points) > maxPoints
		if series.Downsampled {
			series.Points = sampleEvenly(series.Points, maxPoints)
		}
		series.Count = len(series.Points)
		out = append(out, series)
	}
	return out, nil
}

func (view monitoring) singlePingMetricStats(ctx context.Context, ids []string, assigned map[string]models.PingTask, filter map[string]bool, start, end time.Time) ([]visibility.Object, error) {
	out := make([]visibility.Object, 0)
	if !view.Allows("latency") {
		points, err := lossSamples(ctx, ids, assigned, filter, start, end, 4000)
		if err != nil {
			return nil, err
		}
		byEntityTask := make(map[pingLossEntityTask]pingLossSummary)
		for _, point := range points {
			includeLoss(byEntityTask, pingLossEntityTask{entity: point.entity, task: point.task}, point)
		}
		for identity, loss := range byEntityTask {
			values := singlePingStat(identity.entity, identity.task, assigned[identity.task])
			values["loss"] = loss.percent()
			out = append(out, values)
		}
		sortSinglePingMetricStats(out)
		return out, nil
	}
	for _, id := range ids {
		recs, err := view.queryPing(ctx, id, -1, start, end)
		if err != nil {
			return nil, err
		}
		for taskID, summary := range tasks.SummarizePingRecords(recs).Tasks {
			key := strconv.FormatUint(uint64(taskID), 10)
			task, ok := assigned[key]
			if !ok || !task.AppliesToClient(id) || len(filter) > 0 && !filter[key] {
				continue
			}
			values := singlePingStat(id, key, task)
			values["min"], values["max"], values["avg"], values["latest"] = summary.Min, summary.Max, summary.Avg, summary.Latest
			values["p50"], values["p99"], values["p99_p50_ratio"] = summary.P50, summary.P99, summary.P99P50Ratio
			out = append(out, values)
		}
	}
	sortSinglePingMetricStats(out)
	return out, nil
}

func singlePingStat(entity, id string, task models.PingTask) visibility.Object {
	return visibility.Object{"entity_id": entity, "task_id": id, "name": task.Name, "type": task.Type,
		"interval": task.Interval, "tags": map[string]string{"task_id": id}}
}

func sortSinglePingMetricStats(out []visibility.Object) {
	sort.Slice(out, func(i, j int) bool {
		if out[i]["entity_id"] != out[j]["entity_id"] {
			return out[i]["entity_id"].(string) < out[j]["entity_id"].(string)
		}
		return out[i]["task_id"].(string) < out[j]["task_id"].(string)
	})
}
