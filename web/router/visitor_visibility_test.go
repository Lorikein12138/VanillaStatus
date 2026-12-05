package router

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
	"github.com/komari-monitor/komari/cmd/flags"
	"github.com/komari-monitor/komari/database/accounts"
	"github.com/komari-monitor/komari/database/dbcore"
	"github.com/komari-monitor/komari/database/models"
	"github.com/komari-monitor/komari/internal/config"
	"github.com/komari-monitor/komari/internal/metricstore"
	"github.com/komari-monitor/komari/internal/visibility"
	"github.com/komari-monitor/komari/pkg/rpc"
	v2 "github.com/komari-monitor/komari/protocol/v2"
	"github.com/komari-monitor/komari/web/agent"
	"github.com/komari-monitor/komari/web/api"
)

type visibilityJSON map[string]any

func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "komari-router-test-")
	if err != nil {
		panic(err)
	}
	flags.DatabaseType = flags.DatabaseTypeSQLite
	flags.DatabaseFile = filepath.Join(dir, "main.db")
	code := m.Run()
	_ = dbcore.Close()
	_ = os.RemoveAll(dir)
	os.Exit(code)
}

func checkVisibilityKeys(t *testing.T, value visibilityJSON, present, absent []string) {
	t.Helper()
	for _, key := range present {
		if _, ok := value[key]; !ok {
			t.Errorf("missing %s in %v", key, value)
		}
	}
	for _, key := range absent {
		if _, ok := value[key]; ok {
			t.Errorf("unexpected %s in %v", key, value)
		}
	}
}

func TestVisitorVisibilityAcrossPublicTransports(t *testing.T) {
	dir := t.TempDir()
	if err := dbcore.Initialize(); err != nil {
		t.Fatal(err)
	}
	db := dbcore.GetDBInstance()
	t.Cleanup(func() {
		for _, model := range []any{&models.PingTask{}, &models.Session{}, &models.User{}, &models.Client{}} {
			if err := db.Where("1 = 1").Delete(model).Error; err != nil {
				t.Errorf("remove router fixtures for %T: %v", model, err)
			}
		}
		keys := []string{visibility.Key, config.PrivateSiteKey, config.SendIpAddrToGuestKey, config.ApiKeyKey, "tempory_share_token", "tempory_share_token_expire_at"}
		if err := db.Where("key IN ?", keys).Delete(&config.ConfigItem{}).Error; err != nil {
			t.Errorf("remove router configuration fixtures: %v", err)
		}
	})
	set := func(key string, value any) {
		t.Helper()
		if err := config.Set(key, value); err != nil {
			t.Fatalf("set %s: %v", key, err)
		}
	}
	set(metricstore.MetricDBDSNKey, filepath.ToSlash(filepath.Join(dir, "metrics.db")))
	if err := metricstore.InitializeStore(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = metricstore.CloseStoreContext(context.Background()) })
	now := time.Now().UTC()
	publicID, hiddenID, missingID := "visitor-public", "visitor-hidden", "visitor-deleted"
	const adminKey, agentToken = "integration-admin-key", "integration-agent-key"
	set(config.ApiKeyKey, adminKey)
	publicNode := models.Client{
		UUID: publicID, Token: agentToken, Name: "public server", IPv4: "192.0.2.123", IPv6: "2001:db8::123",
		Price: 27, Currency: "CNY", ExpiredAt: &now, BillingCycle: 30,
	}
	hiddenNode := models.Client{UUID: hiddenID, Token: "hidden-node-key", Name: "private server", Hidden: true, Price: 98}
	for _, node := range []models.Client{publicNode, hiddenNode} {
		if err := db.Create(&node).Error; err != nil {
			t.Fatal(err)
		}
	}
	user, err := accounts.CreateAccount("visitor-admin", "integration password")
	if err != nil {
		t.Fatal(err)
	}
	session, err := accounts.CreateSession(user.UUID, 3600, "visitor-integration", "127.0.0.1", "password")
	if err != nil {
		t.Fatal(err)
	}
	expired := models.Session{UUID: user.UUID, Session: "expired-token", Expires: now.Add(-time.Hour)}
	if err := db.Create(&expired).Error; err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{publicID, hiddenID, missingID} {
		report := v2.Report{
			UUID: id, UpdatedAt: now.Add(-2 * time.Minute), Uptime: 91, Process: 6, Message: "agent-free-text",
			CPU:     v2.CPUReport{Name: "hidden-cpu-model", Arch: "amd64", Cores: 4, Usage: 0},
			Ram:     v2.RamReport{Used: 17, Total: 37},
			Network: v2.NetworkReport{Up: 61, Down: 67, TotalUp: 101, TotalDown: 107},
			GPU:     &v2.GPUDetailReport{Count: 1, AverageUsage: 8, DetailedInfo: []v2.GPUDeviceInfo{{Name: "hidden-gpu-model", MemoryTotal: 55, MemoryUsed: 22, Utilization: 8, Temperature: 37}}},
		}
		agent.RecordReport(report)
		agent.SetPresence(id, 1, true)
		t.Cleanup(func() {
			agent.DeleteLatestReport(id)
			agent.SetPresence(id, 1, false)
		})
		if _, err := metricstore.WriteReport(context.Background(), report); err != nil {
			t.Fatal(err)
		}
	}
	publicTask := models.PingTask{Id: 31, Name: "public-check", Target: "private target", Clients: models.StringArray{publicID, hiddenID}}
	hiddenTask := models.PingTask{Id: 32, Name: "private-check", Target: "hidden target", Clients: models.StringArray{hiddenID}}
	mixedTask := models.PingTask{Id: 33, Name: "mixed-bucket", Target: "mixed target", Clients: models.StringArray{publicID}}
	successTask := models.PingTask{Id: 34, Name: "success-bucket", Target: "success target", Clients: models.StringArray{publicID}}
	for _, task := range []models.PingTask{publicTask, hiddenTask, mixedTask, successTask} {
		if err := db.Create(&task).Error; err != nil {
			t.Fatal(err)
		}
	}
	mixedBucket := now.Truncate(time.Minute).Add(-20 * time.Minute)
	for _, point := range []models.PingRecord{
		{Client: publicID, TaskId: publicTask.Id, Time: now.Add(-20 * time.Minute), Value: 83},
		{Client: publicID, TaskId: publicTask.Id, Time: now.Add(-2 * time.Minute), Value: 43},
		{Client: publicID, TaskId: publicTask.Id, Time: now.Add(-time.Minute), Value: -1},
		{Client: hiddenID, TaskId: publicTask.Id, Time: now.Add(-2 * time.Minute), Value: 97},
		{Client: hiddenID, TaskId: hiddenTask.Id, Time: now.Add(-2 * time.Minute), Value: 89},
		{Client: missingID, TaskId: publicTask.Id, Time: now.Add(-2 * time.Minute), Value: 99},
		{Client: publicID, TaskId: mixedTask.Id, Time: mixedBucket.Add(10 * time.Second), Value: 37},
		{Client: publicID, TaskId: mixedTask.Id, Time: mixedBucket.Add(20 * time.Second), Value: -1},
		{Client: publicID, TaskId: successTask.Id, Time: mixedBucket.Add(10 * time.Second), Value: 37},
	} {
		if err := metricstore.WritePingRecord(context.Background(), point); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := metricstore.Compact(context.Background(), now); err != nil {
		t.Fatal(err)
	}

	gin.SetMode(gin.TestMode)
	engine := gin.New()
	engine.Use(api.IdentityMiddleware(), api.PrivateSiteMiddleware())
	Register(engine)
	server := httptest.NewServer(engine)
	defer server.Close()

	request := func(method, route, auth string, body any) (int, []byte) {
		t.Helper()
		var raw []byte
		if body != nil {
			raw, _ = json.Marshal(body)
		}
		req, err := http.NewRequest(method, server.URL+route, bytes.NewReader(raw))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		if auth == "admin-header" {
			req.Header.Set("Authorization", "Bearer "+adminKey)
		} else if auth != "" {
			req.Header.Set("Cookie", auth)
		}
		resp, err := server.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		data, err := io.ReadAll(resp.Body)
		if err != nil {
			t.Fatal(err)
		}
		return resp.StatusCode, data
	}
	call := func(auth, method string, params any) visibilityJSON {
		t.Helper()
		code, raw := request(http.MethodPost, "/api/rpc2", auth, visibilityJSON{"jsonrpc": "2.0", "id": 1, "method": method, "params": params})
		var out visibilityJSON
		if code != 200 || json.Unmarshal(raw, &out) != nil {
			t.Fatalf("%s = %d %s", method, code, raw)
		}
		return out
	}
	result := func(auth, method string, params any) visibilityJSON {
		t.Helper()
		reply := call(auth, method, params)
		value, ok := reply["result"].(map[string]any)
		if !ok {
			t.Fatalf("%s unexpected result: %v", method, reply)
		}
		return value
	}
	adminCookie := "session_token=" + session
	t.Run("defaults and legacy IP intersection", func(t *testing.T) {
		checkVisibilityKeys(t, result("", "common:getNodes", nil), []string{publicID}, []string{hiddenID, missingID})
		node := func() visibilityJSON {
			return result("", "common:getNodes", visibilityJSON{"uuid": publicID})
		}
		checkVisibilityKeys(t, node(), []string{"price", "currency"}, []string{"ipv4", "ipv6", "token"})
		set(config.SendIpAddrToGuestKey, true)
		if got := node()["ipv4"]; got != "192.*.*.*" {
			t.Errorf("masked ipv4 = %v", got)
		}
		_, raw := request(http.MethodGet, "/api/nodes", "", nil)
		if bytes.Contains(raw, []byte("ipv4")) || bytes.Contains(raw, []byte(hiddenID)) {
			t.Errorf("REST nodes leaked an IP or hidden node: %s", raw)
		}
	})

	t.Run("settings validation and administrator scope", func(t *testing.T) {
		policy := visibilityJSON{"price": false, "currency": false, "billing_cycle": false, "expired_at": false,
			"online": false, "hardware": false, "net_down": false, "net_total_down": false, "ip": false, "loss": false}
		if reply := call("admin-header", "admin:editSettings", visibilityJSON{visibility.Key: policy}); reply["error"] != nil {
			t.Fatalf("save: %v", reply)
		}
		for _, invalid := range []any{nil, []any{true}, visibilityJSON{"price": nil}, visibilityJSON{"price": "false"}, visibilityJSON{"unknown": true}} {
			status, raw := request(http.MethodPost, "/api/admin/settings/", adminCookie, visibilityJSON{visibility.Key: invalid, config.SitenameKey: "must not save"})
			if status != 400 {
				t.Fatalf("invalid setting = %d %s", status, raw)
			}
		}
		loaded := result("admin-header", "admin:getSettings", nil)
		if loaded[config.SitenameKey] == "must not save" || loaded[visibility.Key].(map[string]any)["price"] != false {
			t.Fatalf("invalid update was not atomic: %v", loaded)
		}
		for _, auth := range []string{"", "session_token=invalid", "session_token=expired-token"} {
			node := result(auth, "common:getNodes", visibilityJSON{"uuid": publicID})
			checkVisibilityKeys(t, node, []string{"name"}, []string{"price", "currency", "billing_cycle", "expired_at", "auto_renewal", "ipv4", "cpu_name", "updated_at"})
		}
		for _, auth := range []string{adminCookie, "admin-header"} {
			node := result(auth, "common:getNodes", visibilityJSON{"uuid": hiddenID})
			checkVisibilityKeys(t, node, []string{"name", "price", "currency", "token"}, nil)
		}
		status, raw := request(http.MethodPost, "/api/rpc2", "", []visibilityJSON{
			{"jsonrpc": "2.0", "id": 1, "method": "common:getNodes", "params": visibilityJSON{"uuid": publicID}},
			{"jsonrpc": "2.0", "id": 2, "method": "public:getNodesInformation"},
		})
		var batch []visibilityJSON
		if status != 200 || json.Unmarshal(raw, &batch) != nil || len(batch) != 2 || bytes.Contains(raw, []byte(`"price"`)) {
			t.Fatalf("batch did not apply visitor visibility: %d %s", status, raw)
		}
		if reply := call("", "getNodes", nil); reply["error"].(map[string]any)["code"] != float64(rpc.MethodNotFound) {
			t.Fatalf("unregistered alias became callable: %v", reply)
		}
	})

	t.Run("recent load and metrics projections", func(t *testing.T) {
		latest := result("", "common:getNodesLatestStatus", visibilityJSON{"uuids": []string{publicID, hiddenID, missingID}})
		checkVisibilityKeys(t, latest, []string{publicID}, []string{hiddenID, missingID})
		checkVisibilityKeys(t, latest[publicID].(map[string]any), []string{"cpu", "ram", "net_out"}, []string{"online", "time", "uptime", "ram_total", "net_in", "net_total_down"})
		if latest[publicID].(map[string]any)["cpu"] != float64(0) {
			t.Fatalf("authorized zero CPU value changed: %v", latest)
		}
		status, raw := request(http.MethodGet, "/api/recent/"+publicID, "", nil)
		if status != 200 || bytes.Contains(raw, []byte("agent-free-text")) || bytes.Contains(raw, []byte("hidden-gpu-model")) || bytes.Contains(raw, []byte("memory_total")) {
			t.Errorf("recent report projection: %d %s", status, raw)
		}
		hiddenStatus, hiddenOutput := request(http.MethodGet, "/api/recent/"+hiddenID, "", nil)
		missingStatus, missingOutput := request(http.MethodGet, "/api/recent/"+missingID, "", nil)
		if hiddenStatus != missingStatus || !bytes.Equal(hiddenOutput, missingOutput) {
			t.Errorf("recent API distinguishes hidden and missing: %d %s / %d %s", hiddenStatus, hiddenOutput, missingStatus, missingOutput)
		}
		history := result("", "common:getRecords", visibilityJSON{"type": "load", "load_type": "network"})
		groups := history["records"].(map[string]any)
		checkVisibilityKeys(t, groups, []string{publicID}, []string{hiddenID, missingID})
		checkVisibilityKeys(t, groups[publicID].([]any)[0].(map[string]any), []string{"net_out"}, []string{"net_in", "net_total_down", "cpu"})
		_, raw = request(http.MethodGet, "/api/records/load?uuid="+publicID+"&load_type=ram", "", nil)
		if !bytes.Contains(raw, []byte(`"ram":`)) || bytes.Contains(raw, []byte("ram_percent")) || bytes.Contains(raw, []byte("ram_total")) {
			t.Errorf("RAM history derived fields: %s", raw)
		}
		filtered := result("", "public:queryMetrics", visibilityJSON{"metrics": []string{"gpu.device.usage", "net.in.rate"},
			"entity_ids": []string{publicID, hiddenID, missingID}, "hours": 1})
		encoded, _ := json.Marshal(filtered)
		for _, missing := range []string{"device_name", "hidden-gpu-model", "net.in.rate", missingID, hiddenID} {
			if bytes.Contains(encoded, []byte(missing)) {
				t.Errorf("metric query exposed %s: %s", missing, encoded)
			}
		}
		filtered = result("", "public:queryMetrics", visibilityJSON{"metric_key": "gpu.device.usage",
			"entity_id": publicID, "tags": visibilityJSON{"device_name": "hidden-gpu-model"}})
		if filtered["count"] != float64(0) {
			t.Errorf("hidden tag could be probed: %v", filtered)
		}
	})

	t.Run("latest latency survives a failed sample in the same retained bucket", func(t *testing.T) {
		params := visibilityJSON{"uuid": publicID}
		latestPing := func(auth string) visibilityJSON {
			return result(auth, "common:getNodesLatestStatus", params)["ping"].(map[string]any)
		}
		set(visibility.Key, visibilityJSON{"loss": false})
		admin := latestPing(adminCookie)["33"].(map[string]any)
		checkVisibilityKeys(t, admin, []string{"latest", "loss"}, nil)
		if admin["latest"] != float64(-1) || admin["loss"] != float64(100) {
			t.Fatalf("mixed bucket did not exercise the legacy last sample: %v", admin)
		}
		guest := latestPing("")
		restricted, ok := guest["33"].(map[string]any)
		if !ok {
			t.Fatal("the last failed sample hid the successful latency in the same bucket")
		}
		checkVisibilityKeys(t, restricted, []string{"latest", "avg", "min", "max", "tail"}, []string{"loss", "valid", "total"})
		control := guest["34"].(map[string]any)
		for key, want := range map[string]float64{"latest": 37, "avg": 37, "min": 37, "max": 37, "tail": 0} {
			if restricted[key] != want || restricted[key] != control[key] {
				t.Errorf("latency-only %s = %v with a failure and %v without, want %v", key, restricted[key], control[key], want)
			}
		}
		set(visibility.Key, visibilityJSON{})
		full := latestPing("")["33"].(map[string]any)
		if !maps.Equal(admin, full) {
			t.Fatalf("both enabled guest should retain full Ping values: admin=%v guest=%v", admin, full)
		}
		set(visibility.Key, visibilityJSON{"loss": false})
	})

	t.Run("ping variants retain separation and task membership", func(t *testing.T) {
		latency := result("", "public:getPingRecords", visibilityJSON{"task_id": "31", "hours": "1"})
		sawArchivedLatency := false
		for _, record := range latency["records"].([]any) {
			point := record.(map[string]any)
			if value := point["value"].(float64); value < 0 {
				t.Errorf("failed sample exposed via latency: %v", point)
			}
			sawArchivedLatency = sawArchivedLatency || point["value"] == float64(83)
			checkVisibilityKeys(t, point, []string{"value"}, []string{"loss", "total", "valid"})
		}
		if !sawArchivedLatency {
			t.Fatalf("archived successful sample was lost: %v", latency)
		}
		task := latency["tasks"].([]any)[0].(map[string]any)
		checkVisibilityKeys(t, task, []string{"avg", "clients"}, []string{"loss", "total", "target"})
		if members := task["clients"].([]any); len(members) != 1 || members[0] != publicID {
			t.Fatalf("task membership = %v", members)
		}
		hidden := result("", "public:getPingRecords", visibilityJSON{"task_id": "32"})
		if hidden["count"] != float64(0) || hidden["tasks"] != nil {
			t.Fatalf("private task exposed: %v", hidden)
		}
		set(visibility.Key, visibilityJSON{"latency": false})
		loss := result("", "common:getRecords", visibilityJSON{"type": "ping", "uuid": publicID, "hours": 1})
		sawArchivedLoss := false
		for _, record := range loss["records"].([]any) {
			point := record.(map[string]any)
			checkVisibilityKeys(t, point, []string{"loss"}, []string{"value", "latency"})
			stamp, err := time.Parse(time.RFC3339Nano, point["time"].(string))
			if err != nil {
				t.Fatal(err)
			}
			sawArchivedLoss = sawArchivedLoss || stamp.Before(now.Add(-15*time.Minute))
		}
		if !sawArchivedLoss {
			t.Fatalf("archived loss sample was lost: %v", loss)
		}
		stats := result("", "public:getPingMetricStats", visibilityJSON{"uuid": publicID})
		if len(stats["stats"].([]any)) == 0 {
			t.Fatalf("missing loss data: %v", stats)
		}
		checkVisibilityKeys(t, stats["stats"].([]any)[0].(map[string]any), []string{"loss"}, []string{"total", "valid", "min", "avg", "latest"})
	})

	t.Run("open sockets and temporary share revalidate", func(t *testing.T) {
		open := func(path, cookie string) *websocket.Conn {
			t.Helper()
			headers := http.Header{"Origin": {server.URL}, "Cookie": {cookie}}
			conn, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(server.URL, "http")+path, headers)
			if err != nil {
				t.Fatalf("open %s: %v", path, err)
			}
			t.Cleanup(func() { _ = conn.Close() })
			return conn
		}
		read := func(conn *websocket.Conn, payload any) visibilityJSON {
			t.Helper()
			var out visibilityJSON
			_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
			if query, ok := payload.(string); ok {
				err = conn.WriteMessage(websocket.TextMessage, []byte(query))
			} else {
				err = conn.WriteJSON(payload)
			}
			if err != nil {
				t.Fatal(err)
			}
			if err := conn.ReadJSON(&out); err != nil {
				t.Fatal(err)
			}
			return out
		}
		set(visibility.Key, visibilityJSON{"cpu": false, "online": false})
		oldWS := open("/api/clients", adminCookie)
		newWS := open("/api/rpc2", adminCookie)
		rpcGet := visibilityJSON{"jsonrpc": "2.0", "id": 44, "method": "common:getNodesLatestStatus"}
		full := read(oldWS, "get")["data"].(map[string]any)["data"].(map[string]any)
		checkVisibilityKeys(t, full, []string{publicID, hiddenID}, nil)
		if err := accounts.DeleteSession(session); err != nil {
			t.Fatal(err)
		}
		guest := read(oldWS, "get")["data"].(map[string]any)
		checkVisibilityKeys(t, guest, []string{visibility.VersionKey}, []string{"online"})
		guestNodes := guest["data"].(map[string]any)
		checkVisibilityKeys(t, guestNodes, []string{publicID}, []string{hiddenID, missingID})
		report := guestNodes[publicID].(map[string]any)
		checkVisibilityKeys(t, report, []string{"ram"}, []string{"updated_at", "uptime", "message"})
		checkVisibilityKeys(t, report["cpu"].(map[string]any), []string{"name"}, []string{"usage"})
		checkVisibilityKeys(t, read(newWS, rpcGet)["result"].(map[string]any), []string{publicID}, []string{hiddenID})
		version := guest[visibility.VersionKey]
		if err := db.Model(&models.Client{}).Where("uuid = ?", publicID).Update("hidden", true).Error; err != nil {
			t.Fatal(err)
		}
		guest = read(oldWS, "get "+publicID)["data"].(map[string]any)
		if guest[visibility.VersionKey] == version || len(guest["data"].(map[string]any)) != 0 {
			t.Fatalf("stale node list after hiding: %v", guest)
		}
		set(config.PrivateSiteKey, true)
		set("tempory_share_token", "share-key")
		set("tempory_share_token_expire_at", now.Add(time.Hour).Unix())
		shared := open("/api/clients", "temp_key=share-key")
		if reply := read(shared, "get"); reply["status"] != "success" {
			t.Fatalf("active share rejected: %v", reply)
		}
		for _, auth := range []string{"", "temp_key=invalid"} {
			if reply := call(auth, "common:getNodes", nil); reply["error"].(map[string]any)["code"] != float64(rpc.PermissionDenied) {
				t.Errorf("private site accepted %q: %v", auth, reply)
			}
		}
		code, _ := request(http.MethodGet, "/api/nodes?token="+agentToken, "", nil)
		if code != 401 {
			t.Errorf("agent bypassed private site: %d", code)
		}
		set("tempory_share_token_expire_at", now.Add(-time.Hour).Unix())
		if reply := read(shared, "get"); reply["status"] != "error" || reply["data"] != nil {
			t.Fatalf("expired share exposed live data: %v", reply)
		}
	})

	t.Run("corrupt settings fail closed and empty object restores defaults", func(t *testing.T) {
		set(config.PrivateSiteKey, false)
		set(visibility.Key, "corrupt")
		if reply := call("", "common:getNodes", nil); reply["error"] == nil || reply["result"] != nil {
			t.Fatalf("corrupt policy exposed data: %v", reply)
		}
		if err := db.Model(&models.Client{}).Where("uuid = ?", publicID).Update("hidden", false).Error; err != nil {
			t.Fatal(err)
		}
		set(visibility.Key, visibilityJSON{})
		checkVisibilityKeys(t, result("", "common:getNodes", visibilityJSON{"uuid": publicID}), []string{"price", "name", "ipv4"}, nil)
	})
}
