// Package visibility projects public DTOs after all derived fields have
// been calculated. It never edits a report, GPU pointer or cached client.
package visibility

import (
	"bytes"
	"encoding/json"
	"regexp"
	"strings"

	"github.com/nuomiiiii/lite/pkg/config"
	"github.com/nuomiiiii/lite/pkg/rpc"
)

var (
	currencyTag = regexp.MustCompile(`(?i)<\s*(CNY|JPY|USD|EUR|GBP|HKD|TWD|KRW|SGD|CAD|AUD)\s*>`)
	resetTag    = regexp.MustCompile(`(?i)<\s*TRD\s*:\s*[0-9]{1,2}\s*>`)
)

// Apply the theme's compatibility rules to structured public notes too.
// IP fields in legacy notes are untrusted strings, never a masked address.
func SanitizeNote(v config.Visibility, remark string) string {
	raw := strings.TrimSpace(remark)
	if !strings.HasPrefix(raw, "{") {
		return remark
	}
	var note map[string]json.RawMessage
	if json.Unmarshal([]byte(raw), &note) != nil {
		return ""
	}
	for _, key := range []string{"billingDataMod", "planDataMod"} {
		value, ok := note[key]
		if !ok {
			continue
		}
		var data map[string]json.RawMessage
		delete(note, key)
		if json.Unmarshal(value, &data) != nil {
			continue
		}
		if key == "billingDataMod" {
			if !v.Price {
				remove(data, "amount", "currency", "cycle", "startDate")
			}
			if !v.Expiry {
				remove(data, "startDate", "endDate", "autoRenewal")
			}
		} else {
			remove(data, "IPv4", "IPv6")
			if !v.Bandwidth {
				delete(data, "bandwidth")
			}
			if !v.Traffic {
				remove(data, "trafficVol", "trafficType")
			}
			if !v.ReturnRoute {
				delete(data, "networkRoute")
			}
		}
		if len(data) > 0 {
			note[key], _ = json.Marshal(data)
		}
	}
	if len(note) == 0 {
		return ""
	}
	result, _ := json.Marshal(note)
	return string(result)
}

func remove[T any](o map[string]T, keys ...string) {
	for _, key := range keys {
		delete(o, key)
	}
}

func node(v config.Visibility, o map[string]any) {
	if !v.Hardware {
		remove(o, "cpu_name", "cpu_cores", "cpu_physical_cores", "virtualization", "arch", "os", "kernel_version", "gpu_name", "mem_total", "swap_total", "disk_total")
	}
	if !v.Bandwidth {
		delete(o, "bandwidth")
	}
	tags, _ := o["tags"].(string)
	if !v.Traffic {
		for key := range o {
			if strings.HasPrefix(key, "traffic_") || strings.HasPrefix(key, "effective_traffic_") {
				delete(o, key)
			}
		}
		tags = resetTag.ReplaceAllString(tags, "")
	}
	if !v.Price {
		remove(o, "price", "currency", "billing_cycle")
		tags = currencyTag.ReplaceAllString(tags, "")
	}
	o["tags"] = tags
	if !v.Expiry {
		remove(o, "expired_at", "expiry_timezone", "auto_renewal")
	}
	if !v.Price || !v.Expiry {
		remove(o, "remaining_value", "remaining_value_currency")
	}
}

// Decode only restricted responses. UseNumber preserves exact 64-bit byte
// counters and lets us distinguish an omitted field from a real zero.
func project(value any, filter func(any)) (any, *rpc.JsonRpcError) {
	raw, err := json.Marshal(value)
	if err != nil {
		return nil, rpc.MakeError(rpc.InternalError, "Invalid response", nil)
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	var result any
	if err := decoder.Decode(&result); err != nil {
		return nil, rpc.MakeError(rpc.InternalError, "Invalid response", nil)
	}
	filter(result)
	return result, nil
}

// Project only DTOs at the declared collection boundary. Node IDs and
// nested Ping task IDs are arbitrary and can coincide with field names.
func each(value any, filter func(map[string]any)) {
	switch items := value.(type) {
	case []any:
		for _, item := range items {
			if row, ok := item.(map[string]any); ok {
				filter(row)
			}
		}
	case map[string]any:
		for _, item := range items {
			if row, ok := item.(map[string]any); ok {
				filter(row)
			}
		}
	}
}

func Node(v config.Visibility, value any) (any, *rpc.JsonRpcError) {
	if v.Hardware && v.Bandwidth && v.Traffic && v.Price && v.Expiry {
		return value, nil
	}
	return project(value, func(result any) {
		if obj, ok := result.(map[string]any); ok {
			node(v, obj)
		}
	})
}

func Nodes(v config.Visibility, value any) (any, *rpc.JsonRpcError) {
	if v.Hardware && v.Bandwidth && v.Traffic && v.Price && v.Expiry {
		return value, nil
	}
	return project(value, func(result any) {
		each(result, func(o map[string]any) { node(v, o) })
	})
}

func record(v config.Visibility, o map[string]any) {
	if !v.Hardware {
		remove(o, "mem_total", "ram_total", "swap_total", "disk_total", "ram_percent", "swap_percent", "disk_percent", "gpu_count", "gpu_detailed_info", "gpu_devices")
		if cpu, ok := o["cpu"].(map[string]any); ok {
			remove(cpu, "name", "cores", "arch")
		}
		if gpu, ok := o["gpu"].(map[string]any); ok {
			remove(gpu, "count", "detailed_info")
		}
	}
	if !v.Load {
		remove(o, "cpu", "gpu", "gpu_average_usage", "gpu_detailed_info", "ram", "swap", "disk", "ram_percent", "swap_percent", "disk_percent", "load", "load5", "load15", "temp", "net_in", "net_out", "process", "connections", "connections_tcp", "connections_udp")
	}
	if !v.Traffic {
		remove(o, "net_total_up", "net_total_down", "traffic_up", "traffic_down")
	}
	for _, key := range []string{"cpu", "ram", "swap", "disk", "network"} {
		if nested, ok := o[key].(map[string]any); ok {
			if !v.Hardware {
				delete(nested, "total")
			}
			if !v.Load {
				remove(nested, "up", "down")
			}
			if !v.Traffic {
				remove(nested, "totalUp", "totalDown")
			}
			if len(nested) == 0 {
				delete(o, key)
			}
		}
	}
}

func Record(v config.Visibility, value any) (any, *rpc.JsonRpcError) {
	if v.Hardware && v.Load && v.Traffic {
		return value, nil
	}
	return project(value, func(result any) {
		if row, ok := result.(map[string]any); ok {
			record(v, row)
		}
	})
}

// Records accepts a list of reports or a map keyed by node ID.
func Records(v config.Visibility, value any) (any, *rpc.JsonRpcError) {
	if v.Hardware && v.Load && v.Traffic {
		return value, nil
	}
	return project(value, func(result any) {
		each(result, func(row map[string]any) { record(v, row) })
	})
}

// History retains the official response metadata and grouped or flat records.
// GPU details are queried only when both hardware and load are visible.
func History(v config.Visibility, value any) (any, *rpc.JsonRpcError) {
	if v.Hardware && v.Load && v.Traffic {
		return value, nil
	}
	return project(value, func(result any) {
		envelope, ok := result.(map[string]any)
		if !ok {
			return
		}
		if !v.Hardware || !v.Load {
			remove(envelope, "gpu_devices", "has_gpu_data")
		}
		filter := func(row map[string]any) { record(v, row) }
		if groups, ok := envelope["records"].(map[string]any); ok {
			for _, rows := range groups {
				each(rows, filter)
			}
		} else {
			each(envelope["records"], filter)
		}
	})
}
