package api

import (
	"maps"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/komari-monitor/komari/internal/visibility"
	agent_runtime "github.com/komari-monitor/komari/web/agent"
)

func GetClients(c *gin.Context) {
	if !IsWebSocketUpgrade(c) {
		c.JSON(http.StatusBadRequest, gin.H{"status": "error", "error": "Require WebSocket upgrade"})
		return
	}
	conn, err := UpgradeSafeConn(c, EnableWebSocketCompression)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"status": "error", "error": "Failed to upgrade to WebSocket." + err.Error()})
		return
	}
	defer conn.Close()

	for {
		_, raw, err := conn.ReadMessage()
		if err != nil {
			return
		}
		message := string(raw)
		uuid := ""
		switch {
		case message == "get":
		case strings.HasPrefix(message, "get "):
			uuid = strings.TrimSpace(strings.TrimPrefix(message, "get "))
		default:
			if conn.WriteJSON(gin.H{"status": "error", "error": "Invalid message"}) != nil {
				return
			}
			continue
		}

		view, err := visibility.Resolve(IdentifyPrincipal(c), HasTempAccess(c))
		if err != nil || !view.Access {
			if conn.WriteJSON(gin.H{"status": "error", "error": "Monitoring data is unavailable", visibility.VersionKey: view.Version}) != nil {
				return
			}
			continue
		}

		var nodes visibility.Nodes
		if !view.Admin {
			nodes, err = visibility.VisibleNodes()
			if err != nil {
				return
			}
		}
		version := view.WithNodes(nodes).Version
		matches := func(id string) bool {
			return (uuid == "" || id == uuid) && (view.Admin || nodes[id])
		}

		response := gin.H{visibility.VersionKey: version}
		if view.Allows("online") {
			online := []string{}
			for _, id := range agent_runtime.GetAllOnlineUUIDs() {
				if matches(id) {
					online = append(online, id)
				}
			}
			response["online"] = online
		}
		data := map[string]any{}
		for id, report := range agent_runtime.GetLatestReport() {
			if !matches(id) || report == nil {
				continue
			}
			if view.Admin {
				report.UUID = ""
				if report.CPU.Usage == 0 {
					report.CPU.Usage = 0.01
				}
				data[id] = report
			} else if view.HasLoad() || view.AllowsAny("online", "uptime") {
				data[id] = view.Report(*report, false)
			}
		}
		response["data"] = data

		current, err := visibility.Resolve(IdentifyPrincipal(c), HasTempAccess(c))
		if err != nil || current.Version != view.Version {
			return
		}
		if !view.Admin {
			currentNodes, err := visibility.VisibleNodes()
			if err != nil || !maps.Equal(nodes, currentNodes) {
				return
			}
		}
		if conn.WriteJSON(gin.H{"status": "success", "data": response}) != nil {
			return
		}
	}
}
