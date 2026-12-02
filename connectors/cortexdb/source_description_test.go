package cortexdb

import (
	"context"
	"fmt"
	"reflect"
	"testing"

	"github.com/liliang-cn/alchemy/pkg/sink"
)

func TestSourceDescriptionSurvivesWithoutOverwritingStoreProperties(t *testing.T) {
	for _, mode := range []string{"whole", "stream"} {
		for _, prefix := range []string{"_", "trace_"} {
			for _, value := range []any{"Actual README description", nil, map[string]any{"en": "source text", "revision": float64(2)}} {
				t.Run(fmt.Sprintf("%s/%s/%T", mode, prefix, value), func(t *testing.T) {
					res := fixture()
					res.Entities[0].Attributes["description"] = value
					l := openLocal(t, Options{RunID: "description-roundtrip", ReservedPrefix: prefix})
					ctx := context.Background()
					var err error
					if mode == "whole" {
						_, err = l.Load(ctx, res)
					} else {
						_, err = sink.Load(ctx, l, res, sink.Options{Load: "description-roundtrip"})
					}
					if err != nil {
						t.Fatal(err)
					}
					got, err := l.Describe(ctx, "description-roundtrip", res.Entities[0].ID)
					if err != nil {
						t.Fatal(err)
					}
					actual, exists := got.Attributes["description"]
					if !exists || !reflect.DeepEqual(actual, value) {
						t.Fatalf("source description changed: got %#v, want %#v", actual, value)
					}
					if got.Name != res.Entities[0].Name || got.Provenance.Source != res.Entities[0].Provenance.Source {
						t.Fatalf("identity or provenance changed: %+v", got)
					}
					node, err := l.cortex.Graph().GetNode(ctx, entityNodeID("description-roundtrip", res.Entities[0].ID))
					if err != nil {
						t.Fatal(err)
					}
					if _, exists := node.Properties[prefix+keySourceDescription]; !exists {
						t.Fatal("source description has no separate storage field")
					}
					if reflect.DeepEqual(node.Properties["description"], value) && value != nil {
						t.Fatal("source description overwrote CortexDB's description")
					}
				})
			}
		}
	}
}
