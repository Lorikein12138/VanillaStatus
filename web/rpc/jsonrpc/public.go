package jsonrpc

import (
	"context"
	"strconv"
	"time"

	"github.com/komari-monitor/komari/database"
	"github.com/komari-monitor/komari/database/clients"
	"github.com/komari-monitor/komari/database/models"
	"github.com/komari-monitor/komari/database/records"
	"github.com/komari-monitor/komari/internal/visibility"
	"github.com/komari-monitor/komari/pkg/rpc"
	"github.com/komari-monitor/komari/utils"
	agent_runtime "github.com/komari-monitor/komari/web/agent"
)

// public.go
// 公开（guest 可访问）的只读 RPC2 方法。命名空间 public:* 对 guest 开放。
// 这些方法保持与原 REST 接口完全一致的响应形状。

func init() {
	rpc.Allow("public:*", rpc.RoleGuest)
	regPublic("getMe", publicGetMe, "Get current user info (guest-aware)")
	regPublic("getNodesInformation", publicGetNodesInformation, "List visible nodes (basic info)")
	regPublic("getPublicSettings", publicGetPublicSettings, "Get public site settings")
	regPublic("getVersion", publicGetVersion, "Get server version")
	regPublic("getClientRecentRecords", publicGetClientRecentRecords, "Get a client's recent records")
	regPublic("getRecordsByUUID", publicGetRecordsByUUID, "Get load records for a client")
	regPublic("getPingRecords", publicGetPingRecords, "Get ping records")
	regPublic("getPublicPingTasks", publicGetPublicPingTasks, "List public ping tasks")
}

func regPublic(name string, h rpc.Handler, summary string) {
	RegisterWithGroupAndMeta(name, "public", h, &rpc.MethodMeta{Name: "public:" + name, Summary: summary})
}

func publicGetNodesInformation(ctx context.Context, _ *rpc.JsonRpcRequest) (any, *rpc.JsonRpcError) {
	view, rpcErr := monitoringView(ctx)
	if rpcErr != nil {
		return nil, rpcErr
	}
	clientList, err := clients.GetAllClientBasicInfo()
	if err != nil {
		return nil, rpc.MakeError(rpc.InternalError, "Failed to retrieve client information: "+err.Error(), nil)
	}
	if !view.Admin {
		out := make([]visibility.Object, 0, len(clientList))
		for _, node := range clientList {
			if !node.Hidden && view.includes(node.UUID) {
				out = append(out, view.Node(node, false))
			}
		}
		return out, nil
	}
	j := 0
	for i := 0; i < len(clientList); i++ {
		clientList[i].IPv4 = ""
		clientList[i].IPv6 = ""
		clientList[i].Remark = ""
		clientList[i].Version = ""
		clientList[i].Token = ""
		clientList[j] = clientList[i]
		j++
	}
	clientList = clientList[:j]
	return clientList, nil
}

func publicGetPublicSettings(ctx context.Context, _ *rpc.JsonRpcRequest) (any, *rpc.JsonRpcError) {
	p, e := database.GetPublicInfo()
	if e != nil {
		return nil, rpc.MakeError(rpc.InternalError, e.Error(), nil)
	}
	// 临时访问许可由 transport 层在 meta 标注；此处沿用原逻辑判断 temp_key。
	if meta := rpc.MetaFromContext(ctx); meta != nil && meta.TempShareValid {
		p["private_site"] = false
	}
	view, _ := requestVisibility(ctx)
	if view.Access && !view.Admin {
		nodes, err := visibility.VisibleNodes()
		if err != nil {
			return nil, rpc.MakeError(rpc.InternalError, "Failed to read visible nodes", nil)
		}
		view = view.WithNodes(nodes)
	}
	p[visibility.Key] = view.Fields
	p[visibility.VersionKey] = view.Version
	p[visibility.AccessKey] = view.Access
	return p, nil
}

func publicGetVersion(_ context.Context, _ *rpc.JsonRpcRequest) (any, *rpc.JsonRpcError) {
	return map[string]any{
		"version": utils.CurrentVersion,
		"hash":    utils.VersionHash,
	}, nil
}

// publicGetMe 返回当前用户信息；未登录时返回 Guest 占位，保持原 /api/me 的扁平形状。
func publicGetMe(ctx context.Context, _ *rpc.JsonRpcRequest) (any, *rpc.JsonRpcError) {
	guest := map[string]any{"username": "Guest", "logged_in": false}
	meta := rpc.MetaFromContext(ctx)
	if meta == nil || meta.User == nil {
		return guest, nil
	}
	u := meta.User
	return map[string]any{
		"username":    u.Username,
		"logged_in":   true,
		"uuid":        u.UUID,
		"sso_type":    u.SSOType,
		"sso_id":      u.SSOID,
		"2fa_enabled": u.TwoFactor != "",
	}, nil
}

func publicGetClientRecentRecords(ctx context.Context, req *rpc.JsonRpcRequest) (any, *rpc.JsonRpcError) {
	var params struct {
		UUID string `json:"uuid"`
	}
	req.BindParams(&params)
	if params.UUID == "" {
		return nil, rpc.MakeError(rpc.InvalidParams, "UUID is required", nil)
	}
	view, rpcErr := monitoringView(ctx)
	if rpcErr != nil {
		return nil, rpcErr
	}
	if !view.includes(params.UUID) {
		return nil, rpc.MakeError(rpc.InvalidParams, "UUID is required", nil)
	}
	if view.Admin {
		return agent_runtime.GetRecentReports(params.UUID), nil
	}
	out := []visibility.Object{}
	if view.HasLoad() {
		for _, report := range agent_runtime.GetRecentReports(params.UUID) {
			out = append(out, view.Report(report, true))
		}
	}
	return out, nil
}

func publicGetRecordsByUUID(ctx context.Context, req *rpc.JsonRpcRequest) (any, *rpc.JsonRpcError) {
	var params struct {
		UUID     string `json:"uuid"`
		LoadType string `json:"load_type"`
		Hours    string `json:"hours"`
	}
	req.BindParams(&params)
	view, rpcErr := monitoringView(ctx)
	if rpcErr != nil {
		return nil, rpcErr
	}
	if params.UUID == "" || !view.includes(params.UUID) {
		return nil, rpc.MakeError(rpc.InvalidParams, "UUID is required", nil)
	}
	hours := params.Hours
	if hours == "" {
		hours = "4"
	}
	hoursInt, err := strconv.Atoi(hours)
	if err != nil {
		return nil, rpc.MakeError(rpc.InvalidParams, "Invalid hours parameter", nil)
	}
	validLoadTypes := map[string]bool{
		"cpu": true, "gpu": true, "ram": true, "swap": true,
		"load": true, "temp": true, "disk": true, "network": true,
		"process": true, "connections": true, "all": true, "": true,
	}
	if !validLoadTypes[params.LoadType] {
		return nil, rpc.MakeError(rpc.InvalidParams, "Invalid load_type parameter", nil)
	}
	now := time.Now().UTC()
	start := now.Add(-time.Duration(hoursInt) * time.Hour)
	clientRecords, err := view.queryLoad(ctx, params.UUID, params.LoadType, start, now, 0)
	if err != nil {
		return nil, rpc.MakeError(rpc.InternalError, "Failed to fetch records: "+err.Error(), nil)
	}
	response := map[string]any{
		"records": clientRecords,
		"count":   len(clientRecords),
	}
	if params.LoadType != "" && params.LoadType != "all" {
		filtered := filterPublicRecordsByLoadType(clientRecords, params.LoadType)
		response = map[string]any{
			"records":   filtered,
			"count":     len(filtered),
			"load_type": params.LoadType,
		}
	}
	if !view.Admin {
		projected := make([]visibility.Object, 0, len(clientRecords))
		for _, record := range clientRecords {
			projected = append(projected, view.Record(record, params.LoadType, true))
		}
		response["records"] = projected
	}
	if (params.LoadType == "" || params.LoadType == "all" || params.LoadType == "gpu") && view.AllowsAny("gpu", "temperature") {
		gpuRecords, err := view.queryGPU(ctx, params.UUID, start, now)
		if err != nil {
			return nil, rpc.MakeError(rpc.InternalError, "Failed to fetch GPU records: "+err.Error(), nil)
		}
		if len(gpuRecords) > 0 {
			gpuDevices := make(map[string]any)
			for _, record := range gpuRecords {
				deviceKey := strconv.Itoa(record.DeviceIndex)
				if !view.Admin {
					device, _ := gpuDevices[deviceKey].(map[string]any)
					if device == nil {
						device = map[string]any{"device_index": record.DeviceIndex, "records": []visibility.Object{}}
						if view.Allows("hardware") {
							device["device_name"] = record.DeviceName
						}
						gpuDevices[deviceKey] = device
					}
					device["records"] = append(device["records"].([]visibility.Object), view.GPURecord(record))
					continue
				}
				if gpuDevices[deviceKey] == nil {
					gpuDevices[deviceKey] = map[string]any{
						"device_index": record.DeviceIndex,
						"device_name":  record.DeviceName,
						"records":      []models.GPURecord{},
					}
				}
				device := gpuDevices[deviceKey].(map[string]any)
				recs := device["records"].([]models.GPURecord)
				device["records"] = append(recs, record)
				gpuDevices[deviceKey] = device
			}
			response["gpu_devices"] = gpuDevices
			response["has_gpu_data"] = true
		} else {
			response["has_gpu_data"] = false
		}
	}
	return response, nil
}

func publicGetPublicPingTasks(ctx context.Context, _ *rpc.JsonRpcRequest) (any, *rpc.JsonRpcError) {
	view, rpcErr := monitoringView(ctx)
	if rpcErr != nil {
		return nil, rpcErr
	}
	pingTasks, err := view.pingTasks()
	if err != nil {
		return nil, rpc.MakeError(rpc.InternalError, err.Error(), nil)
	}
	type publicPingTask struct {
		Id        uint     `json:"id"`
		Weight    int      `json:"weight"`
		Name      string   `json:"name"`
		Clients   []string `json:"clients"`
		DefaultOn bool     `json:"default_on"`
		Type      string   `json:"type"`
		Interval  int      `json:"interval"`
	}
	out := make([]publicPingTask, len(pingTasks))
	for i, task := range pingTasks {
		out[i] = publicPingTask{
			Id:        task.Id,
			Weight:    task.Weight,
			Name:      task.Name,
			Clients:   task.Clients,
			DefaultOn: task.DefaultOn,
			Type:      task.Type,
			Interval:  task.Interval,
		}
	}
	return out, nil
}

// filterPublicRecordsByLoadType 复刻原 public 接口的字段投影逻辑。
func filterPublicRecordsByLoadType(recs []models.Record, loadType string) []map[string]any {
	out := make([]map[string]any, 0, len(recs))
	for _, r := range recs {
		record := map[string]any{"client": r.Client, "time": r.Time}
		p := records.ProjectLoad(r, loadType)
		switch loadType {
		case "cpu":
			record["cpu"] = *p.Cpu
		case "gpu":
			record["gpu"] = *p.Gpu
		case "ram":
			record["ram"] = *p.Ram
			record["ram_total"] = *p.RamTotal
			if *p.RamTotal > 0 {
				record["ram_percent"] = float32(*p.Ram) / float32(*p.RamTotal) * 100
			}
		case "swap":
			record["swap"] = *p.Swap
			record["swap_total"] = *p.SwapTotal
			if *p.SwapTotal > 0 {
				record["swap_percent"] = float32(*p.Swap) / float32(*p.SwapTotal) * 100
			}
		case "load":
			record["load"] = *p.Load
		case "temp":
			record["temp"] = *p.Temp
		case "disk":
			record["disk"] = *p.Disk
			record["disk_total"] = *p.DiskTotal
			if *p.DiskTotal > 0 {
				record["disk_percent"] = float32(*p.Disk) / float32(*p.DiskTotal) * 100
			}
		case "network":
			record["net_in"] = *p.NetIn
			record["net_out"] = *p.NetOut
			record["net_total_up"] = *p.NetTotalUp
			record["net_total_down"] = *p.NetTotalDown
		case "process":
			record["process"] = *p.Process
		case "connections":
			record["connections"] = *p.Connections
			record["connections_udp"] = *p.ConnectionsUdp
			record["connections_tcp"] = *p.Connections - *p.ConnectionsUdp
		}
		out = append(out, record)
	}
	return out
}

// PUBLIC_PING_RECORDS_PLACEHOLDER

func publicGetPingRecords(ctx context.Context, req *rpc.JsonRpcRequest) (any, *rpc.JsonRpcError) {
	var params struct {
		UUID     string `json:"uuid"`
		TaskID   string `json:"task_id"`
		Hours    string `json:"hours"`
		MaxCount int    `json:"max_count"`
	}
	req.BindParams(&params)
	if params.UUID == "" && params.TaskID == "" {
		return nil, rpc.MakeError(rpc.InvalidParams, "UUID or task_id is required", nil)
	}
	view, rpcErr := monitoringView(ctx)
	if rpcErr != nil {
		return nil, rpcErr
	}

	hours := params.Hours
	if hours == "" {
		hours = "4"
	}
	hoursInt, err := strconv.Atoi(hours)
	if err != nil {
		hoursInt = 4
	}
	endTime := time.Now().UTC()
	startTime := endTime.Add(-time.Duration(hoursInt) * time.Hour)

	taskId := -1
	if params.TaskID != "" {
		taskId, err = strconv.Atoi(params.TaskID)
		if err != nil {
			return nil, rpc.MakeError(rpc.InvalidParams, "Invalid task_id parameter", nil)
		}
	}

	response, err := view.pingHistory(ctx, params.UUID, taskId, params.MaxCount, startTime, endTime, false)
	if err != nil {
		return nil, rpc.MakeError(rpc.InternalError, "Failed to fetch ping records: "+err.Error(), nil)
	}
	return response, nil
}
