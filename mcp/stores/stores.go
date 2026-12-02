// Package stores opens one of the six graph stores by name, for the two
// commands that need one: alchemy-mcp reads a load out of it, alchemy-load
// writes a finished job into it.
//
// It is one function shared by both rather than one each because the two
// halves must agree about what "-store neo4j -uri …" reaches. A reader and a
// writer that opened the same flags differently would have the MCP server
// answering from a store the load never went into, and nothing would say so.
//
// Credentials come from the environment and never from a flag, so that none
// of them is on a command line where ps would show it.
package stores

import (
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/liliang-cn/alchemy/connectors/cortexdb"
	"github.com/liliang-cn/alchemy/connectors/dgraph"
	"github.com/liliang-cn/alchemy/connectors/neo4j"
	"github.com/liliang-cn/alchemy/connectors/pgvector"
	"github.com/liliang-cn/alchemy/connectors/qdrant"
	"github.com/liliang-cn/alchemy/connectors/rdf"
	"github.com/liliang-cn/alchemy/pkg/recall"
	"github.com/liliang-cn/alchemy/pkg/sink"
)

// Names are the stores Open knows, in the order a usage line lists them.
var Names = []string{"cortexdb", "dgraph", "neo4j", "pgvector", "qdrant", "rdf"}

// Store is what every connector is: something a result can be loaded into
// and the eight questions can be asked of.
type Store interface {
	sink.Sink
	recall.Reader
}

// Target says which store and how to reach it.
type Target struct {
	// Name is one of Names.
	Name string
	// URI is the bolt/neo4j URL, the Qdrant, Dgraph or SPARQL base URL, or
	// the CortexDB file path. pgvector takes its DSN from ALCHEMY_MCP_DSN
	// instead, because a DSN carries a password.
	URI string
	// Collection is Qdrant's collection, which that connector requires and
	// will not invent. Ignored by the other stores.
	Collection string
}

// Open returns the store and the function that closes it.
//
// RunID is left empty everywhere: every read takes the load as an argument,
// and sink.Load names the load when it begins writing.
func Open(ctx context.Context, t Target) (Store, func(), error) {
	switch t.Name {
	case "dgraph":
		// The alpha's HTTP address, not its gRPC port: this connector speaks
		// the HTTP API so that a buyer can reproduce any request with curl.
		l, err := dgraph.Open(ctx, dgraph.Options{Endpoint: t.URI, Token: os.Getenv("ALCHEMY_MCP_TOKEN")})
		if err != nil {
			return nil, nil, fmt.Errorf("dgraph: %w", err)
		}
		return l, func() { _ = l.Close() }, nil
	case "cortexdb":
		// No credential: a CortexDB is a file, and reaching it is a matter of
		// having the file.
		l, err := cortexdb.Open(t.URI, cortexdb.Options{})
		if err != nil {
			return nil, nil, fmt.Errorf("cortexdb: %w", err)
		}
		return l, func() { _ = l.Close() }, nil
	case "neo4j":
		l, err := neo4j.Open(ctx, t.URI, os.Getenv("ALCHEMY_MCP_USER"), os.Getenv("ALCHEMY_MCP_PASSWORD"), neo4j.Options{})
		if err != nil {
			return nil, nil, fmt.Errorf("neo4j: %w", err)
		}
		return l, func() { l.Close(ctx) }, nil
	case "pgvector":
		dsn := os.Getenv("ALCHEMY_MCP_DSN")
		if dsn == "" {
			return nil, nil, fmt.Errorf("pgvector needs ALCHEMY_MCP_DSN; a DSN carries a password and " +
				"a password on the command line is a password in ps")
		}
		l, err := pgvector.Open(ctx, dsn, pgvector.Config{})
		if err != nil {
			return nil, nil, fmt.Errorf("pgvector: %w", err)
		}
		return l, l.Close, nil
	case "qdrant":
		if t.Collection == "" {
			return nil, nil, fmt.Errorf("qdrant needs -collection; the connector will not choose where a corpus goes")
		}
		l, err := qdrant.Open(ctx, t.URI, qdrant.Config{Collection: t.Collection})
		if err != nil {
			return nil, nil, fmt.Errorf("qdrant: %w", err)
		}
		return l, func() {}, nil
	case "rdf":
		l, err := rdf.Open(ctx, rdf.Options{Endpoint: t.URI})
		if err != nil {
			return nil, nil, fmt.Errorf("rdf: %w", err)
		}
		return l, func() {}, nil
	}
	return nil, nil, fmt.Errorf("unknown -store %q; the stores are %s", t.Name, strings.Join(Names, ", "))
}
