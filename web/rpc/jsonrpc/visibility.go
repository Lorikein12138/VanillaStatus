package jsonrpc

import (
	"context"
	"maps"

	"github.com/komari-monitor/komari/internal/visibility"
	"github.com/komari-monitor/komari/pkg/rpc"
)

var monitoringMethods = map[string]bool{
	"public:getNodesInformation": true, "public:getClientRecentRecords": true,
	"public:getRecordsByUUID": true, "public:getPingRecords": true, "public:getPublicPingTasks": true,
	"public:listMetricDefinitions": true, "public:queryMetrics": true, "public:getPingMetricStats": true,
	"common:getNodes": true, "common:getNodesLatestStatus": true,
	"common:getNodeRecentStatus": true, "common:getRecords": true,
}

type monitoringKey struct{}
type publicationKey struct{}

type monitoring struct {
	visibility.View
	nodes visibility.Nodes
}

func requestVisibility(ctx context.Context) (visibility.View, error) {
	meta := rpc.MetaFromContext(ctx)
	if meta == nil {
		return visibility.Resolve(nil, false)
	}
	return visibility.Resolve(meta.Principal, meta.TempShareValid)
}

func monitoringView(ctx context.Context) (monitoring, *rpc.JsonRpcError) {
	if view, ok := ctx.Value(monitoringKey{}).(monitoring); ok {
		return view, nil
	}
	view, err := requestVisibility(ctx)
	if err != nil {
		return monitoring{}, rpc.MakeError(rpc.InternalError, "Failed to read visitor visibility", nil)
	}
	if !view.Access {
		return monitoring{}, rpc.MakeError(rpc.PermissionDenied, "Private site enabled, please login first", nil)
	}
	m := monitoring{View: view}
	if !m.Admin {
		m.nodes, err = visibility.VisibleNodes()
		if err != nil {
			return monitoring{}, rpc.MakeError(rpc.InternalError, "Failed to read visible nodes", nil)
		}
	}
	m.View = m.View.WithNodes(m.nodes)
	return m, nil
}

func (m monitoring) includes(uuid string) bool {
	return m.Admin || m.nodes[uuid]
}

func (m monitoring) current(ctx context.Context) bool {
	current, rpcErr := monitoringView(ctx)
	return rpcErr == nil && current.Version == m.Version && maps.Equal(current.nodes, m.nodes)
}
