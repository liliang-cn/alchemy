// Command alchemy-mcp serves one loaded graph to any MCP client.
//
//	alchemy-mcp -store neo4j -uri neo4j://host:7687 -load <load-id>
//
// Credentials come from the environment and never from a flag, for the reason
// the service binary gives: a secret on a command line is a secret in ps.
//
//	ALCHEMY_MCP_USER, ALCHEMY_MCP_PASSWORD   neo4j
//	ALCHEMY_MCP_DSN                          pgvector  (-uri is ignored)
//	ALCHEMY_MCP_TOKEN                        dgraph, when the alpha has ACL on
//
// The store is a flag because the tools are not: every one of the eight is a
// question pkg/recall answers, and which database is behind it is the one thing
// a model asking them never learns.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"strings"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/liliang-cn/alchemy/mcp"
	"github.com/liliang-cn/alchemy/mcp/stores"
)

func main() {
	fs := flag.NewFlagSet("alchemy-mcp", flag.ContinueOnError)
	store := fs.String("store", "", "which store holds the graph: "+strings.Join(stores.Names, ", "))
	uri := fs.String("uri", "", "how to reach it (bolt/neo4j URL, Qdrant or SPARQL base URL, CortexDB file path)")
	collection := fs.String("collection", "", "the Qdrant collection (qdrant only)")
	load := fs.String("load", "", "the load to answer from; every tool is scoped to it")
	if err := fs.Parse(os.Args[1:]); err != nil {
		os.Exit(2)
	}
	if *store == "" || *load == "" {
		fs.Usage()
		fail("both -store and -load are required; a server with no load would be answering from " +
			"whichever import it happened to find, which is the bug the load parameter exists to prevent")
	}

	ctx := context.Background()
	reader, closeIt, err := stores.Open(ctx, stores.Target{Name: *store, URI: *uri, Collection: *collection})
	if err != nil {
		fail(err.Error())
	}
	defer closeIt()

	server, _ := mcp.Serve(reader, *load)
	// stdio, because that is how an MCP client starts a local server: it runs
	// the binary and speaks the protocol down the pipe. Nothing is logged to
	// stdout — that pipe carries the protocol, and a stray line on it is a
	// parse error at the client with no explanation.
	if err := server.Run(ctx, &sdk.StdioTransport{}); err != nil {
		fail(err.Error())
	}
}

func fail(msg string) {
	// stderr, never stdout: stdout is the protocol.
	fmt.Fprintln(os.Stderr, "alchemy-mcp: "+msg)
	os.Exit(1)
}
