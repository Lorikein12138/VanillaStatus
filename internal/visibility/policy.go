// Package visibility defines the disclosure policy used by the public monitoring APIs.
package visibility

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"sort"

	"github.com/komari-monitor/komari/database/dbcore"
	"github.com/komari-monitor/komari/database/models"
	"github.com/komari-monitor/komari/internal/config"
	"github.com/komari-monitor/komari/pkg/rpc"
	"gorm.io/gorm"
)

const (
	Key        = "visitor_visibility"
	VersionKey = "visitor_visibility_version"
	AccessKey  = "visitor_access"
)

var fields = []string{
	"name", "region", "group", "tags", "public_remark", "os", "arch", "hardware", "ip",
	"online", "uptime", "cpu", "load", "memory", "swap", "disk", "process", "connections", "gpu", "temperature",
	"net_up", "net_down", "net_total_up", "net_total_down", "traffic_limit", "traffic_ratio", "latency", "loss",
	"price", "currency", "billing_cycle", "expired_at", "remaining_days", "remaining_value", "total_value", "billing_node_count",
}

type Fields map[string]bool

func defaults(value bool) Fields {
	out := make(Fields, len(fields))
	for _, field := range fields {
		out[field] = value
	}
	return out
}

// Parse validates the stored or proposed JSON value before merging defaults.
func Parse(raw json.RawMessage) (Fields, error) {
	var values map[string]*bool
	if err := json.Unmarshal(raw, &values); err != nil || values == nil {
		return nil, errors.New(Key + " must be an object of boolean values")
	}
	out := defaults(true)
	for field, value := range values {
		if _, known := out[field]; !known {
			return nil, fmt.Errorf("%s contains unknown field %q", Key, field)
		}
		if value == nil {
			return nil, fmt.Errorf("%s field %q must be a boolean", Key, field)
		}
		out[field] = *value
	}
	return out, nil
}

func Configured() (Fields, error) {
	raw, err := config.GetAs[json.RawMessage](Key)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return defaults(true), nil
	}
	if err != nil {
		return nil, err
	}
	return Parse(raw)
}

func readBool(key string) (bool, error) {
	raw, err := config.GetAs[json.RawMessage](key)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	var value *bool
	if err := json.Unmarshal(raw, &value); err != nil || value == nil {
		return false, fmt.Errorf("invalid boolean setting %q", key)
	}
	return *value, nil
}

// Gate evaluates access to monitoring data, keeping administrator access and
// temporary shares separate.
func Gate(principal *rpc.Principal, share bool) (bool, error) {
	if principal != nil && principal.HasRole(rpc.RoleAdmin) {
		return true, nil
	}
	private, err := readBool(config.PrivateSiteKey)
	return err == nil && (!private || share), err
}

type View struct {
	Admin   bool
	Access  bool
	Fields  Fields
	Version string
}

// Resolve supplies an immutable field snapshot for one request. On storage
// failure the returned view denies monitoring, including on public sites.
func Resolve(principal *rpc.Principal, share bool) (View, error) {
	view := View{Admin: principal != nil && principal.HasRole(rpc.RoleAdmin)}
	var err error
	view.Access, err = Gate(principal, share)
	switch {
	case view.Admin:
		view.Fields = defaults(true)
	case view.Access:
		view.Fields, err = Configured()
		if err != nil {
			view.Access = false
		}
		if view.Access && view.Fields["ip"] {
			// Missing or invalid legacy configuration is never an IP grant.
			view.Fields["ip"], _ = readBool(config.SendIpAddrToGuestKey)
		}
	}
	if !view.Access {
		view.Fields = defaults(false)
	}
	f := view.Fields
	f["uptime"] = f["uptime"] && f["online"]
	f["traffic_ratio"] = f["traffic_ratio"] && f["traffic_limit"] && f["net_total_up"] && f["net_total_down"]
	f["remaining_days"] = f["remaining_days"] && f["expired_at"]
	f["remaining_value"] = f["remaining_value"] && f["remaining_days"] && f["price"] && f["currency"] && f["billing_cycle"]
	f["total_value"] = f["total_value"] && f["price"] && f["currency"]
	f["billing_node_count"] = f["billing_node_count"] && f["price"]
	raw, _ := json.Marshal(f) // String keys have deterministic ordering.
	view.Version = fmt.Sprintf("%t:%t:%t:%x", view.Admin, view.Access, share, sha256.Sum256(raw))
	return view, err
}

// WithNodes includes the visitor's visible node set in the client cache key.
func (view View) WithNodes(nodes Nodes) View {
	if !view.Admin && view.Access {
		raw, _ := json.Marshal(nodes.IDs())
		view.Version += fmt.Sprintf(":%x", sha256.Sum256(raw))
	}
	return view
}

func (view View) Allows(field string) bool {
	return view.Admin || view.Fields[field]
}

func (view View) AllowsAny(fields ...string) bool {
	for _, field := range fields {
		if view.Allows(field) {
			return true
		}
	}
	return false
}

type Nodes map[string]bool

// VisibleNodes is an allowlist, including for records that outlive their node.
func VisibleNodes() (Nodes, error) {
	var ids []string
	err := dbcore.GetDBInstance().Model(&models.Client{}).
		Where("hidden = ? OR hidden IS NULL", false).Pluck("uuid", &ids).Error
	if err != nil {
		return nil, err
	}
	out := make(Nodes, len(ids))
	for _, id := range ids {
		out[id] = true
	}
	return out, nil
}

func (nodes Nodes) IDs() []string {
	ids := make([]string, 0, len(nodes))
	for id := range nodes {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}
