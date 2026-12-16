package main

import (
	"bytes"
	"io/fs"
	"os"
	"slices"
	"strings"
	"testing"

	schema "github.com/softsrv/pixelpace-api/db"
)

func TestParseMigrateArgs(t *testing.T) {
	ok := []struct {
		args []string
		want migrateCmd
	}{
		{[]string{"up"}, migrateCmd{op: "up"}},
		{[]string{"version"}, migrateCmd{op: "version"}},
		{[]string{"down"}, migrateCmd{op: "down", n: 1}},
		{[]string{"down", "3"}, migrateCmd{op: "down", n: 3}},
		{[]string{"force", "21"}, migrateCmd{op: "force", n: 21}},
		{[]string{"force", "-1"}, migrateCmd{op: "force", n: -1}},
	}
	for _, tc := range ok {
		got, err := parseMigrateArgs(tc.args)
		if err != nil || got != tc.want {
			t.Errorf("parseMigrateArgs(%q) = %+v, %v; want %+v", tc.args, got, err, tc.want)
		}
	}

	bad := [][]string{
		nil, {"sideways"}, {"up", "2"}, {"version", "x"},
		{"down", "0"}, {"down", "x"}, {"down", "1", "2"},
		{"force"}, {"force", "x"}, {"force", "-2"},
	}
	for _, args := range bad {
		if got, err := parseMigrateArgs(args); err == nil {
			t.Errorf("parseMigrateArgs(%q) = %+v, want an error", args, got)
		}
	}
}

// A bad command line fails with usage before touching config or the database.
func TestRunMigrateUsage(t *testing.T) {
	var out, errOut bytes.Buffer
	if code := runMigrate([]string{"sideways"}, &out, &errOut); code != 2 {
		t.Fatalf("exit code %d, want 2", code)
	}
	if !strings.Contains(errOut.String(), "usage: api migrate") {
		t.Errorf("stderr lacks usage:\n%s", errOut.String())
	}
}

// The binary must carry every migration in db/migrations: the embed pattern
// is the only thing deciding which files ship.
func TestEmbeddedMigrationsMatchDisk(t *testing.T) {
	disk, err := os.ReadDir("../../db/migrations")
	if err != nil {
		t.Fatal(err)
	}
	var want []string
	for _, e := range disk {
		if strings.HasSuffix(e.Name(), ".up.sql") || strings.HasSuffix(e.Name(), ".down.sql") {
			want = append(want, e.Name())
		}
	}
	embedded, err := fs.ReadDir(schema.Migrations, "migrations")
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, e := range embedded {
		got = append(got, e.Name())
	}
	if len(want) == 0 || !slices.Equal(got, want) {
		t.Errorf("embedded migrations = %v\nwant (from db/migrations) %v", got, want)
	}
}
