package jsonrpc

import (
	"context"
	"sort"
	"time"

	"github.com/komari-monitor/komari/database/models"
	recordsdb "github.com/komari-monitor/komari/database/records"
	"github.com/komari-monitor/komari/internal/sampling"
	"github.com/komari-monitor/komari/internal/visibility"
	"github.com/komari-monitor/komari/pkg/rpc"
)

func init() {
	Register("getRecords", getRecords)
}

func getRecords(ctx context.Context, req *rpc.JsonRpcRequest) (any, *rpc.JsonRpcError) {
	var params struct {
		Type     string     `json:"type"`      // "load" | "ping"; default "load"
		UUID     string     `json:"uuid"`      // client uuid; empty = all clients
		Hours    int        `json:"hours"`     // time window in hours; default 1 if start/end not provided
		Start    *time.Time `json:"start"`     // RFC3339 with an explicit timezone (optional)
		End      *time.Time `json:"end"`       // RFC3339 with an explicit timezone (optional)
		LoadType string     `json:"load_type"` // for type=load: cpu|gpu|ram|swap|load|temp|disk|network|process|connections|all
		TaskID   int        `json:"task_id"`   // for type=ping: optional task id; -1 or omitted means all
		MaxCount int        `json:"maxCount"`  // max number of points; -1 unlimited; default 4000
	}
	if err := req.BindParams(&params); err != nil {
		return nil, rpc.MakeError(rpc.InvalidParams, "Invalid request body: "+err.Error(), nil)
	}

	// defaults
	if params.Type == "" {
		params.Type = "load"
	}
	// parse time window
	var startTime, endTime time.Time
	if params.Start != nil || params.End != nil {
		// allow partial: missing end means now
		if params.End == nil {
			endTime = time.Now().UTC()
		} else {
			endTime = params.End.UTC()
		}
		if params.Start == nil {
			// default to 1 hour before end
			startTime = endTime.Add(-1 * time.Hour)
		} else {
			startTime = params.Start.UTC()
		}
	} else {
		hours := params.Hours
		if hours <= 0 {
			hours = 1 // default 1 hour
		}
		endTime = time.Now().UTC()
		startTime = endTime.Add(-time.Duration(hours) * time.Hour)
	}

	view, rpcErr := monitoringView(ctx)
	if rpcErr != nil {
		return nil, rpcErr
	}
	if params.UUID != "" && !view.includes(params.UUID) {
		return nil, rpc.MakeError(rpc.InvalidParams, "UUID not found", params.UUID)
	}

	switch params.Type {
	case "load":
		// resolve maxCount before querying so the store can choose a coarser
		// interval instead of materializing points that will be sampled away.
		maxCount := params.MaxCount
		if maxCount == 0 {
			maxCount = 4000
		}
		recs, err := view.queryLoad(ctx, params.UUID, params.LoadType, startTime, endTime, maxCount)
		if err != nil {
			return nil, rpc.MakeError(rpc.InternalError, "Failed to fetch records", err.Error())
		}
		if !view.Admin {
			groups := make(map[string][]visibility.Object)
			byNode := make(map[string][]models.Record)
			for _, record := range recs {
				byNode[record.Client] = append(byNode[record.Client], record)
			}
			meta := make([]allocationGroup[string], 0, len(byNode))
			for id, records := range byNode {
				sort.Slice(records, func(i, j int) bool { return records[i].Time.Before(records[j].Time) })
				meta = append(meta, allocationGroup[string]{key: id, length: len(records)})
			}
			budget := make(map[string]int)
			if maxCount > 0 && len(recs) > maxCount {
				budget = allocateTargets(meta, maxCount)
			}
			count := 0
			for id, records := range byNode {
				if len(budget) > 0 {
					records = sampleEvenly(records, budget[id])
				}
				group := make([]visibility.Object, 0, len(records))
				for _, record := range records {
					group = append(group, view.Record(record, params.LoadType, false))
				}
				groups[id] = group
				count += len(group)
			}
			response := visibility.Object{"records": groups, "count": count, "from": startTime.UTC(), "to": endTime.UTC()}
			if params.LoadType != "" && params.LoadType != "all" {
				response["load_type"] = params.LoadType
			}
			return response, nil
		}

		// optional load_type filtering -> group by client
		if params.LoadType != "" && params.LoadType != "all" {
			items := filterRecordsByLoadType(recs, params.LoadType)
			grouped := make(map[string][]flatRecord)
			for _, it := range items {
				grouped[it.Client] = append(grouped[it.Client], it)
			}
			// sort and count
			total := 0
			groupsMeta := make([]allocationGroup[string], 0, len(grouped))
			for name := range grouped {
				arr := grouped[name]
				sort.Slice(arr, func(i, j int) bool { return arr[i].Time.Before(arr[j].Time) })
				grouped[name] = arr
				l := len(arr)
				total += l
				groupsMeta = append(groupsMeta, allocationGroup[string]{key: name, length: l})
			}
			// downsample across all clients proportionally
			if maxCount != -1 && total > maxCount {
				targets := allocateTargets(groupsMeta, maxCount)
				total = 0
				for name, k := range targets {
					grouped[name] = sampleEvenly(grouped[name], k)
					total += len(grouped[name])
				}
			}
			return struct {
				Count    int                     `json:"count"`
				Records  map[string][]flatRecord `json:"records"`
				LoadType string                  `json:"load_type"`
				From     time.Time               `json:"from"`
				To       time.Time               `json:"to"`
			}{Count: total, Records: grouped, LoadType: params.LoadType, From: startTime.UTC(), To: endTime.UTC()}, nil
		}
		// default: return full records, grouped by client
		grouped := make(map[string][]models.Record)
		for _, r := range recs {
			grouped[r.Client] = append(grouped[r.Client], r)
		}
		total := 0
		groupsMeta := make([]allocationGroup[string], 0, len(grouped))
		for name := range grouped {
			arr := grouped[name]
			sort.Slice(arr, func(i, j int) bool { return arr[i].Time.Before(arr[j].Time) })
			grouped[name] = arr
			l := len(arr)
			total += l
			groupsMeta = append(groupsMeta, allocationGroup[string]{key: name, length: l})
		}
		if maxCount != -1 && total > maxCount {
			targets := allocateTargets(groupsMeta, maxCount)
			total = 0
			for name, k := range targets {
				grouped[name] = sampleEvenly(grouped[name], k)
				total += len(grouped[name])
			}
		}
		return struct {
			Count   int                        `json:"count"`
			Records map[string][]models.Record `json:"records"`
			From    time.Time                  `json:"from"`
			To      time.Time                  `json:"to"`
		}{Count: total, Records: grouped, From: startTime.UTC(), To: endTime.UTC()}, nil

	case "ping":
		taskID, maxCount := params.TaskID, params.MaxCount
		if taskID == 0 {
			taskID = -1
		}
		if maxCount == 0 {
			maxCount = 4000
		}
		response, err := view.pingHistory(ctx, params.UUID, taskID, maxCount, startTime, endTime, true)
		if err != nil {
			return nil, rpc.MakeError(rpc.InternalError, "Failed to fetch ping records", err.Error())
		}
		return response, nil
	default:
		return nil, rpc.MakeError(rpc.InvalidParams, "Invalid type, expected 'load' or 'ping'", params.Type)
	}
}

// ---------- downsampling helpers ----------

type allocationGroup[K comparable] struct {
	key    K
	length int
}

// allocateTargets splits maxTotal across groups proportionally to their lengths.
func allocateTargets[K comparable](groups []allocationGroup[K], maxTotal int) map[K]int {
	converted := make([]sampling.Group[K], 0, len(groups))
	for _, g := range groups {
		converted = append(converted, sampling.Group[K]{Key: g.key, Length: g.length})
	}
	return sampling.AllocateTargets(converted, maxTotal)
}

func sampleEvenly[T any](in []T, k int) []T {
	return sampling.SampleEvenly(in, k)
}

// flatRecord is the legacy load_type response shape. The selected fields come
// from records.ProjectLoad so public/admin adapters share one switch.
type flatRecord struct {
	Client string    `json:"client"`
	Time   time.Time `json:"time"`
	recordsdb.LoadProjection
}

func filterRecordsByLoadType(recs []models.Record, loadType string) []flatRecord {
	out := make([]flatRecord, 0, len(recs))
	for _, r := range recs {
		out = append(out, flatRecord{
			Client:         r.Client,
			Time:           r.Time,
			LoadProjection: recordsdb.ProjectLoad(r, loadType),
		})
	}
	return out
}
