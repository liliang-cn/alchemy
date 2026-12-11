package main

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPostgresStoreFlagsAndEnv(t *testing.T) {
	got, err := parseFlags([]string{"-store", "postgres", "-store-schema", "alchemy_prod"}, env(map[string]string{
		"ALCHEMY_STORE_DSN_FILE": "/run/secrets/pg-dsn",
	}), io.Discard)
	if err != nil {
		t.Fatalf("parseFlags: %v", err)
	}
	if got.store != storePostgres {
		t.Fatalf("store = %q, want %q", got.store, storePostgres)
	}
	if got.storeSchema != "alchemy_prod" {
		t.Fatalf("storeSchema = %q, want alchemy_prod", got.storeSchema)
	}
	if got.storeDSNFile != "/run/secrets/pg-dsn" {
		t.Fatalf("storeDSNFile = %q", got.storeDSNFile)
	}
}

func TestReadStoreDSN(t *testing.T) {
	t.Run("memory store needs no DSN", func(t *testing.T) {
		dsn, err := readStoreDSN(settings{store: storeMemory}, env(nil))
		if err != nil || dsn != "" {
			t.Fatalf("got (%q, %v), want empty nil", dsn, err)
		}
	})

	t.Run("env supplies DSN", func(t *testing.T) {
		dsn, err := readStoreDSN(settings{store: storePostgres}, env(map[string]string{
			envStoreDSN: "postgres://user:pass@localhost:5432/alchemy",
		}))
		if err != nil {
			t.Fatalf("readStoreDSN: %v", err)
		}
		if dsn != "postgres://user:pass@localhost:5432/alchemy" {
			t.Fatalf("dsn = %q", dsn)
		}
	})

	t.Run("file supplies DSN trimmed", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "dsn")
		if err := os.WriteFile(path, []byte("  postgres://u:secret@db/alchemy\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		dsn, err := readStoreDSN(settings{store: storePostgres, storeDSNFile: path}, env(nil))
		if err != nil {
			t.Fatalf("readStoreDSN: %v", err)
		}
		if dsn != "postgres://u:secret@db/alchemy" {
			t.Fatalf("dsn = %q", dsn)
		}
	})

	t.Run("missing DSN is actionable refusal", func(t *testing.T) {
		_, err := readStoreDSN(settings{store: storePostgres}, env(nil))
		if !errors.Is(err, errNoStoreDSN) {
			t.Fatalf("err = %v, want errNoStoreDSN", err)
		}
		for _, want := range []string{envStoreDSN, "-store-dsn-file"} {
			if !strings.Contains(err.Error(), want) {
				t.Fatalf("error %q does not mention %s", err, want)
			}
		}
	})

	t.Run("unreadable DSN file does not fall back to env", func(t *testing.T) {
		_, err := readStoreDSN(settings{
			store:        storePostgres,
			storeDSNFile: filepath.Join(t.TempDir(), "missing"),
		}, env(map[string]string{envStoreDSN: "postgres://fallback"}))
		if err == nil {
			t.Fatal("readStoreDSN fell back to env for missing file")
		}
	})

	t.Run("empty DSN file is refused", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "dsn")
		if err := os.WriteFile(path, []byte(" \n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := readStoreDSN(settings{store: storePostgres, storeDSNFile: path}, env(nil)); err == nil {
			t.Fatal("readStoreDSN accepted an empty file")
		}
	})
}

func TestStartupLinePrintsPostgresStoreWithoutLeakingDSN(t *testing.T) {
	secretDSN := "postgres://alchemy:super-secret-pg-password@db.internal:5432/alchemy"
	line := startupLine(settings{
		addr:     "127.0.0.1:7431",
		store:    storePostgres,
		storeDSN: secretDSN,
		capacity: 64,
	}, "s3cret-token")
	if !strings.Contains(line, "store=postgres") {
		t.Fatalf("startupLine = %q, want store=postgres", line)
	}
	if strings.Contains(line, "super-secret-pg-password") || strings.Contains(line, secretDSN) {
		t.Fatalf("startupLine leaked the Postgres DSN: %q", line)
	}
}

func TestOpenStoreRefusesPostgresWithoutDSN(t *testing.T) {
	_, err := openStore(context.Background(), settings{store: storePostgres})
	if !errors.Is(err, errNoStoreDSN) {
		t.Fatalf("openStore err = %v, want errNoStoreDSN", err)
	}
}
