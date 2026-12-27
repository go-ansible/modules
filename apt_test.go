package modules

import (
	"context"
	"strings"
	"testing"

	remoteexec "github.com/go-remoteexec/transport"
)

func TestModuleAptAutocleanWithoutName(t *testing.T) {
	conn := newFakeConn(map[string]remoteexec.Result{
		aptAutocleanCmd: {RC: 0, Stdout: "Del python3-example 1.0-1 [42 kB]\n"},
	})
	res, err := moduleApt(context.Background(), conn, map[string]any{"autoclean": true})
	if err != nil {
		t.Fatal(err)
	}
	if !res.Changed {
		t.Fatal("want changed when apt-get autoclean removed files")
	}
	if len(conn.Commands) != 1 || conn.Commands[0] != aptAutocleanCmd {
		t.Fatalf("commands = %v, want only %q", conn.Commands, aptAutocleanCmd)
	}
}

func TestModuleAptAutocleanNothingToRemove(t *testing.T) {
	conn := newFakeConn(map[string]remoteexec.Result{
		aptAutocleanCmd: {RC: 0, Stdout: "Reading package lists...\n"},
	})
	res, err := moduleApt(context.Background(), conn, map[string]any{"autoclean": true})
	if err != nil {
		t.Fatal(err)
	}
	if res.Changed {
		t.Fatal("no Del lines: want unchanged")
	}
}

func TestModuleAptLatestInstallsMissingPackage(t *testing.T) {
	conn := newFakeConn(map[string]remoteexec.Result{
		"dpkg -s curl 2>/dev/null | grep -q '^Status:.*installed'": {RC: 1},
		aptPrefix + "install -y -q curl":                           {RC: 0, Stdout: "The following NEW packages will be installed:\n  curl\n"},
	})
	res, err := moduleApt(context.Background(), conn, map[string]any{"name": "curl", "state": "latest"})
	if err != nil {
		t.Fatal(err)
	}
	if !res.Changed {
		t.Fatal("want changed when installing a missing package")
	}
	for _, c := range conn.Commands {
		if strings.Contains(c, "--only-upgrade") {
			t.Fatalf("missing package must not use --only-upgrade: commands = %v", conn.Commands)
		}
	}
}

func TestModuleAptLatestMixedInstalledAndMissing(t *testing.T) {
	conn := newFakeConn(map[string]remoteexec.Result{
		"dpkg -s a 2>/dev/null | grep -q '^Status:.*installed'": {RC: 0},
		"dpkg -s b 2>/dev/null | grep -q '^Status:.*installed'": {RC: 1},
		aptPrefix + "install -y -q a b":                         {RC: 0, Stdout: "1 upgraded, 1 newly installed, 0 to remove\n"},
	})
	res, err := moduleApt(context.Background(), conn, map[string]any{"name": []any{"a", "b"}, "state": "latest"})
	if err != nil {
		t.Fatal(err)
	}
	if !res.Changed {
		t.Fatal("want changed")
	}
}

func TestModuleAptLatestAlreadyCurrentIsUnchanged(t *testing.T) {
	cmd := aptPrefix + "install -y -q --only-upgrade curl"
	conn := newFakeConn(map[string]remoteexec.Result{
		"dpkg -s curl 2>/dev/null | grep -q '^Status:.*installed'": {RC: 0},
		cmd: {RC: 0, Stdout: "\n0 upgraded, 0 newly installed, 0 to remove and 0 not upgraded.\n"},
	})
	res, err := moduleApt(context.Background(), conn, map[string]any{"name": "curl", "state": "latest"})
	if err != nil {
		t.Fatal(err)
	}
	if res.Changed {
		t.Fatal("apt-get reported 0 upgraded: want unchanged")
	}
}

func TestModuleAptLatestUpgradeIsChanged(t *testing.T) {
	cmd := aptPrefix + "install -y -q --only-upgrade curl"
	conn := newFakeConn(map[string]remoteexec.Result{
		"dpkg -s curl 2>/dev/null | grep -q '^Status:.*installed'": {RC: 0},
		cmd: {RC: 0, Stdout: "1 upgraded, 0 newly installed, 0 to remove and 1 not upgraded.\n"},
	})
	res, err := moduleApt(context.Background(), conn, map[string]any{"name": "curl", "state": "latest"})
	if err != nil {
		t.Fatal(err)
	}
	if !res.Changed {
		t.Fatal("apt-get upgraded a package: want changed")
	}
}

func TestModuleAptCacheValidTimeSkipsFreshCache(t *testing.T) {
	conn := newFakeConn(map[string]remoteexec.Result{
		aptCacheAgeCmd: {RC: 0, Stdout: "100\n"},
		"dpkg -s curl 2>/dev/null | grep -q '^Status:.*installed'": {RC: 0},
	})
	res, err := moduleApt(context.Background(), conn, map[string]any{
		"name": "curl", "update_cache": true, "cache_valid_time": 3600,
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.Changed {
		t.Fatal("want unchanged")
	}
	for _, c := range conn.Commands {
		if c == aptUpdateCmd {
			t.Fatalf("fresh cache must skip apt-get update: commands = %v", conn.Commands)
		}
	}
	if len(conn.Commands) == 0 || conn.Commands[0] != aptCacheAgeCmd {
		t.Fatalf("commands = %v, want cache age probe first", conn.Commands)
	}
}

func TestModuleAptCacheValidTimeUpdatesStaleCache(t *testing.T) {
	conn := newFakeConn(map[string]remoteexec.Result{
		aptCacheAgeCmd: {RC: 0, Stdout: "7200\n"},
		aptUpdateCmd:   {RC: 0},
		"dpkg -s curl 2>/dev/null | grep -q '^Status:.*installed'": {RC: 0},
	})
	res, err := moduleApt(context.Background(), conn, map[string]any{
		"name": "curl", "cache_valid_time": 3600,
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.Changed {
		t.Fatal("package already installed: want unchanged")
	}
	ranUpdate := false
	for _, c := range conn.Commands {
		if c == aptUpdateCmd {
			ranUpdate = true
		}
	}
	if !ranUpdate {
		t.Fatalf("stale cache: commands = %v, want apt-get update", conn.Commands)
	}
}

func TestModuleAptUpdateCacheOnly(t *testing.T) {
	conn := newFakeConn(map[string]remoteexec.Result{
		aptUpdateCmd: {RC: 0},
	})
	res, err := moduleApt(context.Background(), conn, map[string]any{"update_cache": true})
	if err != nil {
		t.Fatal(err)
	}
	if !res.Changed || len(conn.Commands) != 1 || conn.Commands[0] != aptUpdateCmd {
		t.Fatalf("res = %+v commands = %v, want cache-updated result", res, conn.Commands)
	}
	if res.Extra["cache_updated"] != true {
		t.Fatalf("cache_updated = %#v, want true", res.Extra["cache_updated"])
	}
}

func TestModuleAptCacheValidTimeOnlyFresh(t *testing.T) {
	conn := newFakeConn(map[string]remoteexec.Result{
		aptCacheAgeCmd: {RC: 0, Stdout: "10\n"},
	})
	res, err := moduleApt(context.Background(), conn, map[string]any{"cache_valid_time": 3600})
	if err != nil {
		t.Fatal(err)
	}
	if res.Changed {
		t.Fatalf("res = %+v, want unchanged", res)
	}
	if res.Extra["cache_updated"] != false {
		t.Fatalf("cache_updated = %#v, want false", res.Extra["cache_updated"])
	}
}
