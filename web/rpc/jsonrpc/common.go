package jsonrpc

import (
	"context"
	"fmt"
	"math"
	"sort"
	"time"

	"github.com/komari-monitor/komari/database/clients"
	"github.com/komari-monitor/komari/database/models"
	"github.com/komari-monitor/komari/internal/metricstore"
	"github.com/komari-monitor/komari/internal/visibility"
	"github.com/komari-monitor/komari/pkg/rpc"
	v2 "github.com/komari-monitor/komari/protocol/v2"
	"github.com/komari-monitor/komari/utils"
	agent_runtime "github.com/komari-monitor/komari/web/agent"

	cache "github.com/patrickmn/go-cache"
)

// pingstats:<uuid>
var pingStatsCache = cache.New(1*time.Minute, 2*time.Minute)

type pingStat struct {
	Name   string  `json:"name"`
	Latest int     `json:"latest"`
	Avg    int     `json:"avg"`
	Tail   float64 `json:"tail"` // (P99-P50)/P50
	Loss   float64 `json:"loss"` // 丢包率 %
	Min    int     `json:"min"`
	Max    int     `json:"max"`
}

// getPingStatsForNode 计算并缓存节点最近 1 小时 ping 统计
func getPingStatsForNode(uuid string, pingTasks []models.PingTask) map[string]pingStat {
	if uuid == "" {
		return map[string]pingStat{}
	}
	key := fmt.Sprintf("pingstats:%s", uuid)
	if v, ok := pingStatsCache.Get(key); ok {
		if m, ok2 := v.(map[string]pingStat); ok2 {
			return m
		}
	}
	assigned := assignedPingTasks(uuid, pingTasks)
	if len(assigned) == 0 {
		empty := map[string]pingStat{}
		pingStatsCache.Set(key, empty, cache.DefaultExpiration)
		return empty
	}
	end := time.Now().UTC()
	start := end.Add(-1 * time.Hour)
	recs, err := metricstore.GetPingRecords(context.Background(), uuid, -1, start, end)
	if err != nil || len(recs) == 0 {
		empty := map[string]pingStat{}
		pingStatsCache.Set(key, empty, cache.DefaultExpiration)
		return empty
	}
	result := summarizeNodePingStats(assigned, recs)
	pingStatsCache.Set(key, result, cache.DefaultExpiration)
	return result
}

func assignedPingTasks(uuid string, pingTasks []models.PingTask) []models.PingTask {
	assigned := make([]models.PingTask, 0, 4)
	for _, t := range pingTasks {
		if t.AppliesToClient(uuid) {
			assigned = append(assigned, t)
		}
	}
	return assigned
}

func summarizeNodePingStats(assigned []models.PingTask, recs []models.PingRecord) map[string]pingStat {
	grouped := make(map[uint][]models.PingRecord)
	for _, r := range recs {
		for _, t := range assigned {
			if r.TaskId == t.Id {
				grouped[r.TaskId] = append(grouped[r.TaskId], r)
				break
			}
		}
	}
	result := make(map[string]pingStat, len(grouped))
	for _, t := range assigned {
		records := grouped[t.Id]
		if len(records) == 0 {
			continue
		}
		latest := -1
		var latestTs time.Time
		values := make([]int, 0, len(records))
		sum := 0
		valid := 0
		total := 0
		lossCount := 0
		minLat := 0
		maxLat := 0
		for _, r := range records {
			total++
			if r.Value < 0 { // 丢包
				lossCount++
				continue
			}
			values = append(values, r.Value)
			sum += r.Value
			valid++
			if valid == 1 || r.Value < minLat {
				minLat = r.Value
			}
			if r.Value > maxLat {
				maxLat = r.Value
			}
			ts := r.Time
			if latestTs.IsZero() || ts.After(latestTs) {
				latestTs = ts
				latest = r.Value
			}
		}
		avg := 0
		if valid > 0 {
			avg = sum / valid
		}
		p50, p99 := 0, 0
		if len(values) > 0 {
			sort.Ints(values)
			percentile := func(vals []int, pct float64) int {
				if len(vals) == 0 {
					return 0
				}
				if pct <= 0 {
					return vals[0]
				}
				if pct >= 1 {
					return vals[len(vals)-1]
				}
				pos := (float64(len(vals) - 1)) * pct
				lo := int(math.Floor(pos))
				hi := int(math.Ceil(pos))
				if lo == hi {
					return vals[lo]
				}
				frac := pos - float64(lo)
				v := float64(vals[lo]) + (float64(vals[hi])-float64(vals[lo]))*frac
				return int(math.Round(v))
			}
			p50 = percentile(values, 0.50)
			p99 = percentile(values, 0.99)
		}
		tail := 0.0
		if p50 > 0 && p99 >= p50 {
			tail = float64(p99-p50) / float64(p50)
		}
		lossRate := 0.0
		if total > 0 {
			lossRate = float64(lossCount) / float64(total) * 100
		}
		result[fmt.Sprintf("%d", t.Id)] = pingStat{
			Name:   t.Name,
			Latest: latest,
			Avg:    avg,
			Tail:   tail,
			Loss:   lossRate,
			Min:    minLat,
			Max:    maxLat,
		}
	}
	return result
}

func init() {
	RegisterWithGroupAndMeta("getNodes", "common",
		func(ctx context.Context, req *rpc.JsonRpcRequest) (any, *rpc.JsonRpcError) {
			return getNodes(ctx, req)
		},
		&rpc.MethodMeta{
			Name:    "getNodes",
			Summary: "Get all nodes",
			Params: []rpc.ParamMeta{
				{
					Name:        "uuid",
					Description: "Specify the UUID of the node",
					Required:    false,
					Type:        "string",
				},
			},
			Returns: "Client | { [uuid]: Client }",
		},
	)
	RegisterWithGroupAndMeta("getNodesLatestStatus", "common",
		func(ctx context.Context, req *rpc.JsonRpcRequest) (any, *rpc.JsonRpcError) {
			return getNodesLatestStatus(ctx, req)
		},
		&rpc.MethodMeta{
			Name:    "getNodesLatestStatus",
			Summary: "Get latest status reports (single node or map).",
			Params: []rpc.ParamMeta{
				{
					Name:        "uuid",
					Description: "Specify the UUID of the node (optional)",
					Required:    false,
					Type:        "string",
				},
				{
					Name:        "uuids",
					Description: "Specify multiple UUIDs (array) to get subset (ignored if uuid provided)",
					Required:    false,
					Type:        "string[]",
				},
			},
			Returns: "Record | { [uuid]: Record }",
		},
	)
	Register("getMe", func(ctx context.Context, req *rpc.JsonRpcRequest) (any, *rpc.JsonRpcError) {
		return getMe(ctx, req)
	})
	Register("getPublicInfo", getPublicInfo)
	Register("getVersion", getVersion)
	Register("getNodeRecentStatus", getNodeRecentStatus)
}

func getNodes(ctx context.Context, req *rpc.JsonRpcRequest) (any, *rpc.JsonRpcError) {
	var params struct {
		UUID string `json:"uuid"`
	}
	req.BindParams(&params)
	view, rpcErr := monitoringView(ctx)
	if rpcErr != nil {
		return nil, rpcErr
	}
	cinfo, err := clients.GetAllClientBasicInfo()
	if err != nil {
		return nil, rpc.MakeError(rpc.InternalError, "Failed to get client info", nil)
	}
	if !view.Admin {
		nodes := make(map[string]visibility.Object)
		for _, node := range cinfo {
			if !node.Hidden && view.includes(node.UUID) {
				nodes[node.UUID] = view.Node(node, true)
			}
		}
		if params.UUID != "" {
			if node, ok := nodes[params.UUID]; ok {
				return node, nil
			}
			return nil, rpc.MakeError(rpc.InvalidParams, "Node not found", params.UUID)
		}
		return nodes, nil
	}
	if params.UUID != "" {
		for _, node := range cinfo {
			if node.UUID == params.UUID {
				return node, nil
			}
		}
		return nil, rpc.MakeError(rpc.InvalidParams, "Node not found", params.UUID)
	}

	// 返回以 uuid 为键的字典（每个 value 自身也包含 uuid 字段）
	nodeMap := make(map[string]models.Client, len(cinfo))
	for _, node := range cinfo {
		nodeMap[node.UUID] = node
	}
	return nodeMap, nil
}

func gpuUsageFromReport(rep *v2.Report) float32 {
	if rep == nil || rep.GPU == nil {
		return 0
	}
	return float32(rep.GPU.AverageUsage)
}

func getPublicInfo(ctx context.Context, req *rpc.JsonRpcRequest) (any, *rpc.JsonRpcError) {
	return publicGetPublicSettings(ctx, req)
}

func getNodesLatestStatus(ctx context.Context, req *rpc.JsonRpcRequest) (any, *rpc.JsonRpcError) {
	var params struct {
		UUID  string   `json:"uuid"`
		UUIDs []string `json:"uuids"`
	}
	req.BindParams(&params)

	view, rpcErr := monitoringView(ctx)
	if rpcErr != nil {
		return nil, rpcErr
	}
	if !view.HasLoad() && !view.AllowsAny("online", "uptime", "latency", "loss") {
		if params.UUID == "" {
			return map[string]visibility.Object{}, nil
		}
		if !view.includes(params.UUID) {
			return nil, rpc.MakeError(rpc.InvalidParams, "Node not found", params.UUID)
		}
		return visibility.Object{"client": params.UUID}, nil
	}
	latest := agent_runtime.GetLatestReport()
	onlineUUIDs := agent_runtime.GetAllOnlineUUIDs()
	onlineSet := make(map[string]bool, len(onlineUUIDs))
	for _, uuid := range onlineUUIDs {
		onlineSet[uuid] = true
	}

	for uuid := range latest {
		if !view.includes(uuid) {
			delete(latest, uuid)
		}
	}

	// 如果指定 uuid 但找不到，直接返回 not found
	if params.UUID != "" {
		if _, ok := latest[params.UUID]; !ok {
			return nil, rpc.MakeError(rpc.InvalidParams, "Node not found", params.UUID)
		}
	}

	type recordLike struct {
		Client          string              `json:"client"`
		Time            time.Time           `json:"time"`
		Cpu             float32             `json:"cpu"`
		Gpu             float32             `json:"gpu"`
		GpuCount        int                 `json:"gpu_count,omitempty"`
		GpuAverageUsage float64             `json:"gpu_average_usage,omitempty"`
		GpuDetailedInfo []v2.GPUDeviceInfo  `json:"gpu_detailed_info,omitempty"`
		Ram             int64               `json:"ram"`
		RamTotal        int64               `json:"ram_total"`
		Swap            int64               `json:"swap"`
		SwapTotal       int64               `json:"swap_total"`
		Load            float32             `json:"load"`
		Load5           float32             `json:"load5"`
		Load15          float32             `json:"load15"`
		Temp            float32             `json:"temp"`
		Disk            int64               `json:"disk"`
		DiskTotal       int64               `json:"disk_total"`
		NetIn           int64               `json:"net_in"`
		NetOut          int64               `json:"net_out"`
		NetTotalUp      int64               `json:"net_total_up"`
		NetTotalDown    int64               `json:"net_total_down"`
		Process         int                 `json:"process"`
		Connections     int                 `json:"connections"`
		ConnectionsUdp  int                 `json:"connections_udp"`
		Online          bool                `json:"online"`
		Uptime          int64               `json:"uptime"`
		Ping            map[string]pingStat `json:"ping"`
	}

	respMap := make(map[string]any, len(latest))

	// 预取所有 ping 任务
	pingTasks, _ := view.pingTasks()
	pingEnd := time.Now().UTC()

	appendOne := func(uuid string, rep *v2.Report) {
		if rep == nil {
			return
		}
		var stats map[string]pingStat
		if view.Allows("loss") {
			stats = getPingStatsForNode(uuid, pingTasks)
		} else if view.Allows("latency") {
			stats = view.latestLatencyStats(ctx, uuid, pingTasks, pingEnd)
		}
		if !view.Admin {
			item := view.Record(models.Record{
				Client: uuid, Time: rep.UpdatedAt, Cpu: float32(rep.CPU.Usage), Gpu: gpuUsageFromReport(rep),
				Ram: rep.Ram.Used, RamTotal: rep.Ram.Total, Swap: rep.Swap.Used, SwapTotal: rep.Swap.Total,
				Load: float32(rep.Load.Load1), Disk: rep.Disk.Used, DiskTotal: rep.Disk.Total,
				NetIn: rep.Network.Down, NetOut: rep.Network.Up, NetTotalUp: rep.Network.TotalUp, NetTotalDown: rep.Network.TotalDown,
				Process: rep.Process, Connections: rep.Connections.TCP + rep.Connections.UDP, ConnectionsUdp: rep.Connections.UDP,
			}, "", false)
			delete(item, "traffic_up")
			delete(item, "traffic_down")
			if !view.Allows("online") {
				delete(item, "time")
			} else {
				item["online"] = onlineSet[uuid]
			}
			if view.Allows("uptime") {
				item["uptime"] = rep.Uptime
			}
			if view.Allows("load") {
				item["load5"], item["load15"] = rep.Load.Load5, rep.Load.Load15
			}
			if rep.GPU != nil {
				if view.Allows("hardware") {
					item["gpu_count"] = rep.GPU.Count
				}
				if view.Allows("gpu") {
					item["gpu_average_usage"] = rep.GPU.AverageUsage
				}
				if view.AllowsAny("gpu", "temperature", "hardware") {
					item["gpu_detailed_info"] = view.GPUDevices(rep.GPU.DetailedInfo)
				}
			}
			if view.AllowsAny("latency", "loss") {
				item["ping"] = view.projectLatestPing(uuid, pingTasks, stats)
			}
			respMap[uuid] = item
			return
		}
		rl := recordLike{
			Client:         uuid,
			Time:           rep.UpdatedAt,
			Cpu:            float32(rep.CPU.Usage),
			Gpu:            gpuUsageFromReport(rep),
			Ram:            rep.Ram.Used,
			RamTotal:       rep.Ram.Total,
			Swap:           rep.Swap.Used,
			SwapTotal:      rep.Swap.Total,
			Load:           float32(rep.Load.Load1),
			Load5:          float32(rep.Load.Load5),
			Load15:         float32(rep.Load.Load15),
			Temp:           0,
			Disk:           rep.Disk.Used,
			DiskTotal:      rep.Disk.Total,
			NetIn:          rep.Network.Down,
			NetOut:         rep.Network.Up,
			NetTotalUp:     rep.Network.TotalUp,
			NetTotalDown:   rep.Network.TotalDown,
			Process:        rep.Process,
			Connections:    rep.Connections.TCP + rep.Connections.UDP,
			ConnectionsUdp: rep.Connections.UDP,
			Online:         onlineSet[uuid],
			Uptime:         rep.Uptime,
			Ping:           stats,
		}
		if rep.GPU != nil {
			rl.GpuCount = rep.GPU.Count
			rl.GpuAverageUsage = rep.GPU.AverageUsage
			rl.GpuDetailedInfo = rep.GPU.DetailedInfo
		}
		respMap[uuid] = rl
	}

	// 选择逻辑
	if params.UUID != "" { // 单个
		appendOne(params.UUID, latest[params.UUID])
		return respMap[params.UUID], nil
	}
	selected := map[string]bool{}
	if len(params.UUIDs) > 0 {
		for _, id := range params.UUIDs {
			selected[id] = true
		}
		for uuid, rep := range latest {
			if selected[uuid] {
				appendOne(uuid, rep)
			}
		}
		return respMap, nil
	}
	for uuid, rep := range latest {
		appendOne(uuid, rep)
	}
	return respMap, nil
}

func getMe(ctx context.Context, _ *rpc.JsonRpcRequest) (any, *rpc.JsonRpcError) {
	var resp struct {
		TwoFAEnabled bool   `json:"2fa_enabled"`
		LoggedIn     bool   `json:"logged_in"`
		SSOId        string `json:"sso_id"`
		SSOType      string `json:"sso_type"`
		Username     string `json:"username"`
		UUID         string `json:"uuid"`
	}

	meta := rpc.MetaFromContext(ctx)

	switch meta.Principal.Type {
	case rpc.PrincipalUser, rpc.PrincipalAPIKey:
		if meta.User == nil {
			resp.LoggedIn = true
			resp.Username = "api_key"
			return resp, nil
		}
		resp.TwoFAEnabled = meta.User.TwoFactor != ""
		resp.LoggedIn = true
		resp.SSOId = meta.User.SSOID
		resp.SSOType = meta.User.SSOType
		resp.Username = meta.User.Username
		resp.UUID = meta.User.UUID
		return resp, nil
	case rpc.PrincipalAnonymous:
		resp.LoggedIn = false
		return resp, nil
	case rpc.PrincipalAgent:
		resp.LoggedIn = true
		resp.SSOId = "client"
		resp.SSOType = "client"
		resp.Username = "client"
		resp.UUID = meta.ClientToken
		client, err := clients.GetClientUUIDByToken(meta.ClientToken)
		if err != nil {
			resp.UUID = client
		}
		return resp, nil
	default:
		resp.LoggedIn = false
		return resp, nil
	}
}

func getVersion(_ context.Context, _ *rpc.JsonRpcRequest) (any, *rpc.JsonRpcError) {
	return struct {
		Version string `json:"version"`
		Hash    string `json:"hash"`
	}{
		Version: utils.CurrentVersion,
		Hash:    utils.VersionHash,
	}, nil
}

func getNodeRecentStatus(ctx context.Context, req *rpc.JsonRpcRequest) (any, *rpc.JsonRpcError) {
	var params struct {
		UUID string `json:"uuid"`
	}
	req.BindParams(&params)
	if params.UUID == "" {
		return nil, rpc.MakeError(rpc.InvalidParams, "UUID is required", params)
	}
	view, rpcErr := monitoringView(ctx)
	if rpcErr != nil {
		return nil, rpcErr
	}
	if !view.includes(params.UUID) {
		return nil, rpc.MakeError(rpc.InvalidParams, "UUID is required", params)
	}

	reports := agent_runtime.GetRecentReports(params.UUID)
	if !view.Admin {
		out := []visibility.Object{}
		if view.HasLoad() {
			for _, report := range reports {
				item := view.Record(models.Record{
					Client: params.UUID, Time: report.UpdatedAt, Cpu: float32(report.CPU.Usage), Gpu: gpuUsageFromReport(&report),
					Ram: report.Ram.Used, RamTotal: report.Ram.Total, Swap: report.Swap.Used, SwapTotal: report.Swap.Total,
					Load: float32(report.Load.Load1), Disk: report.Disk.Used, DiskTotal: report.Disk.Total,
					NetIn: report.Network.Down, NetOut: report.Network.Up, NetTotalUp: report.Network.TotalUp, NetTotalDown: report.Network.TotalDown,
					Process: report.Process, Connections: report.Connections.TCP + report.Connections.UDP, ConnectionsUdp: report.Connections.UDP,
				}, "", false)
				delete(item, "traffic_up")
				delete(item, "traffic_down")
				out = append(out, item)
			}
		}
		return visibility.Object{"count": len(out), "records": out}, nil
	}

	// 扁平化为 { count, records: [] }
	type flatRecord struct {
		Client         string    `json:"client"`
		Time           time.Time `json:"time"`
		Cpu            float32   `json:"cpu"`
		Gpu            float32   `json:"gpu"`
		Ram            int64     `json:"ram"`
		RamTotal       int64     `json:"ram_total"`
		Swap           int64     `json:"swap"`
		SwapTotal      int64     `json:"swap_total"`
		Load           float32   `json:"load"`
		Temp           float32   `json:"temp"`
		Disk           int64     `json:"disk"`
		DiskTotal      int64     `json:"disk_total"`
		NetIn          int64     `json:"net_in"`
		NetOut         int64     `json:"net_out"`
		NetTotalUp     int64     `json:"net_total_up"`
		NetTotalDown   int64     `json:"net_total_down"`
		Process        int       `json:"process"`
		Connections    int       `json:"connections"`
		ConnectionsUdp int       `json:"connections_udp"`
	}

	resp := struct {
		Count   int          `json:"count"`
		Records []flatRecord `json:"records"`
	}{
		Count:   0,
		Records: []flatRecord{},
	}

	if len(reports) == 0 {
		return resp, nil
	}

	resp.Records = make([]flatRecord, 0, len(reports))
	for _, r := range reports {
		fr := flatRecord{
			Client:         params.UUID,
			Time:           r.UpdatedAt,
			Cpu:            float32(r.CPU.Usage),
			Gpu:            gpuUsageFromReport(&r),
			Ram:            r.Ram.Used,
			RamTotal:       r.Ram.Total,
			Swap:           r.Swap.Used,
			SwapTotal:      r.Swap.Total,
			Load:           float32(r.Load.Load1),
			Temp:           0,
			Disk:           r.Disk.Used,
			DiskTotal:      r.Disk.Total,
			NetIn:          r.Network.Down,
			NetOut:         r.Network.Up,
			NetTotalUp:     r.Network.TotalUp,
			NetTotalDown:   r.Network.TotalDown,
			Process:        r.Process,
			Connections:    r.Connections.TCP + r.Connections.UDP,
			ConnectionsUdp: r.Connections.UDP,
		}
		resp.Records = append(resp.Records, fr)
	}
	resp.Count = len(resp.Records)
	return resp, nil
}
