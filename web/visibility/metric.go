package visibility

import (
	"github.com/nuomiiiii/lite/database/metricstore"
	"github.com/nuomiiiii/lite/pkg/config"
)

// Metric applies the same policy to definitions and time series.
func Metric(v config.Visibility, key string) bool {
	switch key {
	case "memory.total", "swap.total", "disk.total":
		// Legacy capacity metrics survive a storage upgrade.
		return v.Hardware
	case "temperature":
		return v.Load
	case metricstore.MetricPingLatency, metricstore.MetricPingLoss:
		return true
	case metricstore.MetricNetTotalUp, metricstore.MetricNetTotalDown, metricstore.MetricTrafficUp, metricstore.MetricTrafficDown:
		return v.Traffic
	case metricstore.MetricGPUMemTotal, metricstore.MetricGPUMem, metricstore.MetricGPUDeviceUsage, metricstore.MetricGPUTemp:
		// Per-device series carry hardware identifiers in both tags and labels.
		return v.Hardware && v.Load
	default:
		return v.Load
	}
}
