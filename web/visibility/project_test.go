package visibility

import (
	"encoding/json"
	"testing"

	"github.com/nuomiiiii/lite/pkg/config"
)

func TestRecordsKeepPublicFieldsWithoutShapeMarkers(t *testing.T) {
	// Filtering belongs to the response boundary even when a field is omitted.
	row := map[string]any{"cpu": 12, "net_total_down": int64(9007199254740993), "uptime": 0}
	rows := map[string][]map[string]any{"client": {row}}
	result, err := History(config.Visibility{Traffic: true}, map[string]any{"records": rows, "count": 1})
	if err != nil {
		t.Fatal(err)
	}
	raw, marshalErr := json.Marshal(result)
	if marshalErr != nil {
		t.Fatal(marshalErr)
	}
	const want = `{"count":1,"records":{"client":[{"net_total_down":9007199254740993,"uptime":0}]}}`
	if string(raw) != want {
		t.Fatalf("unexpected history: %s", raw)
	}
	if row["cpu"] != 12 {
		t.Fatal("source mutated")
	}
}
