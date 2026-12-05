package visibility

import (
	"strings"

	"github.com/komari-monitor/komari/database/models"
	v2 "github.com/komari-monitor/komari/protocol/v2"
)

type Object map[string]any

func (view View) add(out Object, field string, values Object) {
	if view.Allows(field) {
		for key, value := range values {
			out[key] = value
		}
	}
}

func (view View) Node(node models.Client, allowIP bool) Object {
	out := Object{"uuid": node.UUID, "weight": node.Weight, "hidden": node.Hidden, "created_at": node.CreatedAt}
	view.add(out, "name", Object{"name": node.Name})
	view.add(out, "region", Object{"region": node.Region})
	view.add(out, "group", Object{"group": node.Group})
	view.add(out, "tags", Object{"tags": node.Tags})
	if node.PublicRemark != "" {
		view.add(out, "public_remark", Object{"public_remark": node.PublicRemark})
	}
	view.add(out, "os", Object{"os": node.OS, "kernel_version": node.KernelVersion})
	view.add(out, "arch", Object{"arch": node.Arch})
	view.add(out, "hardware", Object{
		"cpu_name": node.CpuName, "cpu_cores": node.CpuCores, "cpu_physical_cores": node.CpuPhysicalCores,
		"gpu_name": node.GpuName, "virtualization": node.Virtualization,
		"mem_total": node.MemTotal, "swap_total": node.SwapTotal, "disk_total": node.DiskTotal,
	})
	if allowIP && view.Allows("ip") {
		if node.IPv4 != "" {
			out["ipv4"] = strings.SplitN(node.IPv4, ".", 2)[0] + ".*.*.*"
		}
		if node.IPv6 != "" {
			out["ipv6"] = strings.SplitN(node.IPv6, ":", 2)[0] + ":*:*:*:*:*:*:*"
		}
	}
	view.add(out, "online", Object{"updated_at": node.UpdatedAt})
	view.add(out, "price", Object{"price": node.Price})
	view.add(out, "currency", Object{"currency": node.Currency})
	view.add(out, "billing_cycle", Object{"billing_cycle": node.BillingCycle})
	view.add(out, "expired_at", Object{"expired_at": node.ExpiredAt, "auto_renewal": node.AutoRenewal})
	view.add(out, "traffic_limit", Object{"traffic_limit": node.TrafficLimit, "traffic_limit_type": node.TrafficLimitType})
	return out
}

func (view View) GPUDevices(devices []v2.GPUDeviceInfo) []Object {
	out := make([]Object, 0, len(devices))
	for _, device := range devices {
		item := Object{}
		view.add(item, "hardware", Object{"name": device.Name, "memory_total": device.MemoryTotal})
		view.add(item, "gpu", Object{"memory_used": device.MemoryUsed, "utilization": device.Utilization})
		view.add(item, "temperature", Object{"temperature": device.Temperature})
		if len(item) > 0 {
			out = append(out, item)
		}
	}
	return out
}

func addObject(out Object, key string, value Object) {
	if len(value) > 0 {
		out[key] = value
	}
}

func (view View) Report(report v2.Report, recent bool) Object {
	out := Object{}
	if recent && report.UUID != "" {
		out["uuid"] = report.UUID
	}
	cpu := Object{}
	if report.CPU.Name != "" {
		view.add(cpu, "hardware", Object{"name": report.CPU.Name})
	}
	if report.CPU.Cores != 0 {
		view.add(cpu, "hardware", Object{"cores": report.CPU.Cores})
	}
	if report.CPU.Arch != "" {
		view.add(cpu, "arch", Object{"arch": report.CPU.Arch})
	}
	view.add(cpu, "cpu", Object{"usage": report.CPU.Usage})
	addObject(out, "cpu", cpu)

	for _, memory := range []struct {
		key, field  string
		used, total int64
	}{
		{"ram", "memory", report.Ram.Used, report.Ram.Total},
		{"swap", "swap", report.Swap.Used, report.Swap.Total},
		{"disk", "disk", report.Disk.Used, report.Disk.Total},
	} {
		item := Object{}
		view.add(item, "hardware", Object{"total": memory.total})
		view.add(item, memory.field, Object{"used": memory.used})
		addObject(out, memory.key, item)
	}
	view.add(out, "load", Object{"load": report.Load})
	network := Object{}
	view.add(network, "net_up", Object{"up": report.Network.Up})
	view.add(network, "net_down", Object{"down": report.Network.Down})
	view.add(network, "net_total_up", Object{"totalUp": report.Network.TotalUp})
	view.add(network, "net_total_down", Object{"totalDown": report.Network.TotalDown})
	addObject(out, "network", network)
	view.add(out, "connections", Object{"connections": report.Connections})
	if report.GPU != nil {
		gpu := Object{}
		view.add(gpu, "hardware", Object{"count": report.GPU.Count})
		view.add(gpu, "gpu", Object{"average_usage": report.GPU.AverageUsage})
		if view.AllowsAny("hardware", "gpu", "temperature") {
			gpu["detailed_info"] = view.GPUDevices(report.GPU.DetailedInfo)
		}
		addObject(out, "gpu", gpu)
	}
	view.add(out, "uptime", Object{"uptime": report.Uptime})
	view.add(out, "process", Object{"process": report.Process})
	if recent {
		out["updated_at"] = report.UpdatedAt
	} else {
		view.add(out, "online", Object{"updated_at": report.UpdatedAt})
	}
	return out
}

func (view View) HasLoad() bool {
	return view.AllowsAny("cpu", "gpu", "memory", "swap", "load", "temperature", "disk", "net_up",
		"net_down", "net_total_up", "net_total_down", "process", "connections")
}

func (view View) Record(r models.Record, loadType string, rest bool) Object {
	out := Object{"client": r.Client, "time": r.Time}
	all := loadType == "" || loadType == "all"
	add := func(load, field string, values Object) {
		if all || load == loadType {
			view.add(out, field, values)
		}
	}
	add("cpu", "cpu", Object{"cpu": r.Cpu})
	add("gpu", "gpu", Object{"gpu": r.Gpu})
	for _, m := range []struct {
		load, field string
		used, total int64
	}{
		{"ram", "memory", r.Ram, r.RamTotal}, {"swap", "swap", r.Swap, r.SwapTotal}, {"disk", "disk", r.Disk, r.DiskTotal},
	} {
		add(m.load, m.field, Object{m.load: m.used})
		if view.Allows(m.field) {
			add(m.load, "hardware", Object{m.load + "_total": m.total})
			if rest && loadType == m.load && m.total > 0 && view.Allows("hardware") {
				out[m.load+"_percent"] = float32(m.used) / float32(m.total) * 100
			}
		}
	}
	add("load", "load", Object{"load": r.Load})
	if r.Temp != 0 {
		add("temp", "temperature", Object{"temp": r.Temp})
	}
	add("network", "net_down", Object{"net_in": r.NetIn})
	add("network", "net_up", Object{"net_out": r.NetOut})
	add("network", "net_total_up", Object{"net_total_up": r.NetTotalUp})
	add("network", "net_total_down", Object{"net_total_down": r.NetTotalDown})
	if all {
		view.add(out, "net_total_up", Object{"traffic_up": r.TrafficUp})
		view.add(out, "net_total_down", Object{"traffic_down": r.TrafficDown})
	}
	add("process", "process", Object{"process": r.Process})
	add("connections", "connections", Object{"connections": r.Connections, "connections_udp": r.ConnectionsUdp})
	if rest && loadType == "connections" && view.Allows("connections") {
		out["connections_tcp"] = r.Connections - r.ConnectionsUdp
	}
	return out
}

func (view View) GPURecord(r models.GPURecord) Object {
	out := Object{"client": r.Client, "time": r.Time, "device_index": r.DeviceIndex}
	view.add(out, "hardware", Object{"device_name": r.DeviceName, "mem_total": r.MemTotal})
	view.add(out, "gpu", Object{"mem_used": r.MemUsed, "utilization": r.Utilization})
	view.add(out, "temperature", Object{"temperature": r.Temperature})
	return out
}

// PingTasks keeps a copy of each public task with only its visible members.
func (nodes Nodes) PingTasks(in []models.PingTask) []models.PingTask {
	out := make([]models.PingTask, 0, len(in))
	for _, task := range in {
		members := make(models.StringArray, 0, len(task.Clients))
		for _, id := range task.Clients {
			if nodes[id] {
				members = append(members, id)
			}
		}
		if len(members) == 0 && len(task.Clients) != 0 {
			continue
		}
		if task.Clients != nil {
			task.Clients = members
		}
		out = append(out, task)
	}
	return out
}
