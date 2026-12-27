package modules

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	remoteexec "github.com/go-remoteexec/transport"
)

const (
	aptPrefix       = "DEBIAN_FRONTEND=noninteractive apt-get "
	aptUpdateCmd    = aptPrefix + "update -q"
	aptAutocleanCmd = aptPrefix + "autoclean -y"
	// aptCacheAgeCmd reports the age in seconds of the same timestamp
	// real Ansible checks: the periodic update-success stamp when it
	// exists, otherwise the package lists directory mtime. A missing
	// cache reports 0 mtime, hence a large positive age.
	aptCacheAgeCmd = `echo $(( $(date +%s) - $(stat -c %Y /var/lib/apt/periodic/update-success-stamp 2>/dev/null || stat -c %Y /var/lib/apt/lists 2>/dev/null || echo 0) ))`
)

// moduleApt implements (a subset of) Ansible's `apt` module for
// Debian/Ubuntu package management.
//
// Args: name (string or []string; required unless autoclean or
// update_cache/cache_valid_time is given); state (present|installed|
// absent|latest, default "present"); update_cache (bool, default
// false) — run `apt-get update` first; cache_valid_time (int seconds,
// default 0) — with update_cache, skip the update when the cache is
// newer than this; autoclean (bool, default false) — run `apt-get
// autoclean` and do not require a package name.
func moduleApt(ctx context.Context, conn remoteexec.Connection, args map[string]any) (Result, error) {
	names := argStringList(args, "name")
	if len(names) == 0 {
		if s, err := requireString(args, "name"); err == nil {
			names = []string{s}
		}
	}
	state := argString(args, "state", "present")
	updateCache := argBool(args, "update_cache", false)
	cacheValidTime := argInt(args, "cache_valid_time", 0)
	autoclean := argBool(args, "autoclean", false)
	cacheWanted := updateCache || cacheValidTime > 0

	if len(names) == 0 && !autoclean && !cacheWanted {
		return Result{}, errArg("apt: missing required argument: name")
	}

	cacheUpdated := false
	if cacheWanted {
		needUpdate := true
		if cacheValidTime > 0 {
			ageOut, err := run(ctx, conn, aptCacheAgeCmd)
			if err != nil {
				return Result{}, err
			}
			if age, err := strconv.Atoi(strings.TrimSpace(ageOut)); err == nil && age <= cacheValidTime {
				needUpdate = false
			}
		}
		if needUpdate {
			if _, err := run(ctx, conn, aptUpdateCmd); err != nil {
				return Result{}, err
			}
			cacheUpdated = true
		}
	}

	if len(names) == 0 {
		result := Ok("apt cache is up to date")
		if cacheUpdated {
			result = Changed("apt cache updated")
		}
		if autoclean {
			out, err := run(ctx, conn, aptAutocleanCmd)
			if err != nil {
				return Result{}, err
			}
			if strings.Contains(out, "Del ") {
				result = Changed("apt cache cleaned")
			}
		}
		if cacheWanted {
			result = result.WithExtra("cache_updated", cacheUpdated)
		}
		return result, nil
	}

	changed := false
	switch state {
	case "absent":
		for _, name := range names {
			installed, err := dpkgInstalled(ctx, conn, name)
			if err != nil {
				return Result{}, err
			}
			if !installed {
				continue
			}
			if _, err := run(ctx, conn, aptPrefix+"remove -y -q "+shellQuote(name)); err != nil {
				return Result{}, err
			}
			changed = true
		}

	case "latest":
		// Real state=latest installs packages that are missing and
		// upgrades installed ones. `--only-upgrade` alone skipped a
		// missing package entirely; plain install covers both when
		// anything is missing, while --only-upgrade stays for the
		// all-installed case (where it also avoids installing new
		// dependencies? apt install on installed packages still
		// upgrades, so the distinction is only keeping the command
		// matching the installed-package path).
		missing := false
		for _, name := range names {
			installed, err := dpkgInstalled(ctx, conn, name)
			if err != nil {
				return Result{}, err
			}
			if !installed {
				missing = true
				break
			}
		}
		cmd := aptPrefix + "install -y -q "
		if !missing {
			cmd += "--only-upgrade "
		}
		cmd += quoteAll(names)
		out, err := run(ctx, conn, cmd)
		if err != nil {
			return Result{}, err
		}
		changed = !aptNoChanges(out)

	default: // "present" / "installed"
		var toInstall []string
		for _, name := range names {
			installed, err := dpkgInstalled(ctx, conn, name)
			if err != nil {
				return Result{}, err
			}
			if !installed {
				toInstall = append(toInstall, name)
			}
		}
		if len(toInstall) == 0 {
			return Ok("all packages already installed"), nil
		}
		if _, err := run(ctx, conn, aptPrefix+"install -y -q "+quoteAll(toInstall)); err != nil {
			return Result{}, err
		}
		changed = true
	}

	if changed {
		return Changed(strings.Join(names, ", ")), nil
	}
	return Ok("unchanged"), nil
}

// aptNoChanges recognises apt-get's own "nothing to do" summary line.
// The leading newline real checks is stripped by run's TrimSpace, so
// match a whole trimmed line instead of a substring (which would also
// match e.g. "10 upgraded, 0 newly installed...").
func aptNoChanges(out string) bool {
	const zero = "0 upgraded, 0 newly installed, 0 to remove"
	for _, line := range strings.Split(out, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), zero) {
			return true
		}
	}
	return false
}

func dpkgInstalled(ctx context.Context, conn remoteexec.Connection, name string) (bool, error) {
	res, err := conn.Exec(ctx, "dpkg -s "+shellQuote(name)+" 2>/dev/null | grep -q '^Status:.*installed'", nil)
	if err != nil {
		return false, fmt.Errorf("checking package %s: %w", name, err)
	}
	return res.RC == 0, nil
}

func quoteAll(names []string) string {
	quoted := make([]string, len(names))
	for i, n := range names {
		quoted[i] = shellQuote(n)
	}
	return strings.Join(quoted, " ")
}
