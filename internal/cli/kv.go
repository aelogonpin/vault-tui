package cli

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/hashicorp/vault/api"
	"vault-tui/internal/i18n"
	"vault-tui/internal/vault"
)

var kvUsage = i18n.N(`Usage: vault-tui kv <command> [flags] <args>

Non-interactive versions of the TUI's secret operations on KV v2 engines.
Paths are <mount>/<path>; a trailing "/" means a folder (e.g. acme/apps/).

Commands:
  mounts                     list KV engines
  ls       <mount>[/<folder>] list a folder
  get      <path>            show a secret (--version N, --field KEY)
  put      <path> k=v ...    write a new version (k=@file reads a file; --merge keeps other keys)
  versions <path>            version history
  mkdir    <folder>          create an empty folder (writes a .keep placeholder)
  rename   <path> <new-name> rename a secret, or a folder if <path> ends in "/" (leaf name only)
  cp       <src> <dst-folder> copy a secret, or a whole folder if <src> ends in "/", keeping its name
  mv       <src> <dst-folder> like cp, then remove the source (only after every copy succeeded)
  delete   <path>            soft-delete the latest version (recoverable)
  destroy  <path> --yes      permanently remove a secret and all its versions

Values given to put are stored as JSON when they parse as JSON (numbers,
true/false, null, objects, arrays), otherwise as plain strings — wrap in
quotes ('k="123"') to force a string. Existing targets are never
overwritten by rename/cp/mv without --force.

Run 'vault-tui kv <command> -h' for the flags of a command.

Examples:
  vault-tui kv ls acme/apps/
  vault-tui kv get acme/approle --field VAULT-ROLE-ID
  vault-tui kv put acme/app/db user=app password=@./pass.txt port=5432
  vault-tui kv mv acme/old-folder/ other-client/imported/
`)

type kvOpts struct {
	jsonOut bool
	version int
	field   string
	merge   bool
	force   bool
	yes     bool
}

type kvCommand struct {
	help  string
	args  string // usage of the positionals
	nargs func(n int) bool
	flags func(fs *flag.FlagSet, o *kvOpts)
	run   func(ctx context.Context, r Runner, c *api.Client, o *kvOpts, args []string) error
}

func exactly(n int) func(int) bool { return func(k int) bool { return k == n } }

var kvCommands = map[string]kvCommand{
	"mounts": {help: i18n.N("List the KV secret engines (v1 ones can't be used by this tool)."), nargs: exactly(0), run: kvMounts},
	"ls":     {help: i18n.N("List a folder. Folders end in \"/\"."), args: "<mount>[/<folder>]", nargs: exactly(1), run: kvList},
	"get": {help: i18n.N("Show a secret's key/value pairs."), args: "<path>", nargs: exactly(1), run: kvGet, flags: func(fs *flag.FlagSet, o *kvOpts) {
		fs.IntVar(&o.version, "version", 0, i18n.T("read this version instead of the latest"))
		fs.StringVar(&o.field, "field", "", i18n.T("print only this key's value (raw, for scripts)"))
	}},
	"put": {help: i18n.N("Write key=value pairs as a new version. k=@file reads the value from a file."), args: "<path> <key=value>...", nargs: func(n int) bool { return n >= 2 }, run: kvPut, flags: func(fs *flag.FlagSet, o *kvOpts) {
		fs.BoolVar(&o.merge, "merge", false, i18n.T("keep the secret's other existing keys (default: replace the whole key set, like the TUI editor)"))
	}},
	"versions": {help: i18n.N("Show the version history, newest first."), args: "<path>", nargs: exactly(1), run: kvVersions},
	"mkdir":    {help: i18n.N("Create an empty folder (KV has no real folders: this writes a .keep placeholder secret)."), args: "<folder>", nargs: exactly(1), run: kvMkdir},
	"rename":   {help: i18n.N("Rename a secret (or a folder, if <path> ends in \"/\"). Only the last segment changes.\nThis is copy + delete: the version history is not carried over."), args: "<path> <new-name>", nargs: exactly(2), run: kvRename, flags: forceFlag},
	"cp":       {help: i18n.N("Copy a secret (or a whole folder, if <src> ends in \"/\") into <dst-folder>, keeping its name. Works across mounts."), args: "<src> <dst-folder>", nargs: exactly(2), run: kvCopyMove("copy"), flags: forceFlag},
	"mv":       {help: i18n.N("Move a secret (or a whole folder, if <src> ends in \"/\") into <dst-folder>, keeping its name. Works across mounts.\nSources are removed only after every copy succeeded. The version history is not carried over."), args: "<src> <dst-folder>", nargs: exactly(2), run: kvCopyMove("move"), flags: forceFlag},
	"delete":   {help: i18n.N("Soft-delete the latest version (recoverable with Vault's undelete)."), args: "<path>", nargs: exactly(1), run: kvDelete},
	"destroy": {help: i18n.N("PERMANENTLY remove a secret and all of its versions. Requires --yes."), args: "<path>", nargs: exactly(1), run: kvDestroy, flags: func(fs *flag.FlagSet, o *kvOpts) {
		fs.BoolVar(&o.yes, "yes", false, i18n.T("confirm the permanent destroy"))
	}},
}

func forceFlag(fs *flag.FlagSet, o *kvOpts) {
	fs.BoolVar(&o.force, "force", false, i18n.T("allow overwriting what's already at the destination (as a new version there)"))
}

// KV runs `vault-tui kv <args...>` and returns the exit code.
func (r Runner) KV(args []string) int {
	if r.Connect == nil {
		r.Connect = Connect
	}
	args = i18n.StripLeadingLang(args)
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" || args[0] == "help" {
		fmt.Fprint(r.Stderr, i18n.T(kvUsage))
		if len(args) == 0 {
			return ExitUsage
		}
		return ExitOK
	}
	sub, rest := args[0], args[1:]
	cmd, ok := kvCommands[sub]
	if !ok {
		fmt.Fprint(r.Stderr, i18n.T("vault-tui kv: unknown command %q", sub)+"\n\n"+i18n.T(kvUsage))
		return ExitUsage
	}

	fs := flag.NewFlagSet("vault-tui kv "+sub, flag.ContinueOnError)
	fs.SetOutput(r.Stderr)
	var cfg vault.Config
	RegisterConnFlags(fs, &cfg)
	o := &kvOpts{}
	fs.BoolVar(&o.jsonOut, "json", false, i18n.T("print the result as JSON"))
	if cmd.flags != nil {
		cmd.flags(fs, o)
	}
	fs.Usage = func() {
		fmt.Fprint(r.Stderr, i18n.T("Usage: vault-tui kv %s [flags] %s", sub, cmd.args)+"\n\n"+i18n.T(cmd.help)+"\n\n"+i18n.T("Flags:")+"\n")
		PrintFlags(fs, r.Stderr)
	}
	pos, err := parseInterspersed(fs, rest)
	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return ExitOK
		}
		return ExitUsage
	}
	ApplySecretEnv(&cfg)
	if !cmd.nargs(len(pos)) {
		fmt.Fprintln(r.Stderr, i18n.T("Usage: vault-tui kv %s [flags] %s", sub, cmd.args))
		return ExitUsage
	}
	if sub == "destroy" && !o.yes {
		fmt.Fprintln(r.Stderr, i18n.T("vault-tui kv destroy: this permanently removes %s and ALL its versions; re-run with --yes to confirm", pos[0]))
		return ExitUsage
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	client, err := r.Connect(ctx, cfg, r.Stderr)
	if err != nil {
		fmt.Fprintln(r.Stderr, "vault-tui:", err)
		return ExitError
	}
	if err := cmd.run(ctx, r, client, o, pos); err != nil {
		fmt.Fprintln(r.Stderr, "vault-tui:", err)
		return ExitError
	}
	return ExitOK
}

// kvTarget is a <mount>/<path> argument resolved against the server's KV
// v2 mounts.
type kvTarget struct {
	mount, path string
	folder      bool // argument ended in "/"
}

func (t kvTarget) String() string { return joinPath(t.mount, t.path) }

// resolve splits arg into mount and path. allowRoot accepts a bare mount
// (path "").
func resolve(ctx context.Context, c *api.Client, arg string, allowRoot bool) (kvTarget, error) {
	mounts, err := vault.ListKVMounts(ctx, c)
	if err != nil {
		return kvTarget{}, err
	}
	t := kvTarget{folder: strings.HasSuffix(strings.TrimSpace(arg), "/")}
	full := strings.Trim(strings.TrimSpace(arg), "/")
	for _, m := range mounts {
		mp := strings.Trim(m.Path, "/")
		if full == mp || strings.HasPrefix(full, mp+"/") {
			if len(mp) <= len(t.mount) {
				continue
			}
			if m.Version != "2" {
				return kvTarget{}, fmt.Errorf(i18n.T("%s is a KV v%s engine; only KV v2 is supported"), mp, m.Version)
			}
			t.mount = mp
			t.path = strings.Trim(strings.TrimPrefix(full, mp), "/")
		}
	}
	if t.mount == "" {
		return kvTarget{}, fmt.Errorf(i18n.T("%q is not under any KV engine (see 'vault-tui kv mounts')"), arg)
	}
	if t.path == "" {
		if !allowRoot {
			return kvTarget{}, fmt.Errorf(i18n.T("%q is a mount; give a path inside it"), arg)
		}
		t.folder = true
	}
	return t, nil
}

func (r Runner) printJSON(v interface{}) {
	enc := json.NewEncoder(r.Stdout)
	enc.SetIndent("", "  ")
	_ = enc.Encode(v)
}

func kvMounts(ctx context.Context, r Runner, c *api.Client, o *kvOpts, _ []string) error {
	mounts, err := vault.ListKVMounts(ctx, c)
	if err != nil {
		return err
	}
	if o.jsonOut {
		type m struct {
			Path    string `json:"path"`
			Version string `json:"version"`
		}
		out := []m{}
		for _, mt := range mounts {
			out = append(out, m{strings.Trim(mt.Path, "/"), mt.Version})
		}
		r.printJSON(out)
		return nil
	}
	for _, mt := range mounts {
		note := ""
		if mt.Version != "2" {
			note = "  " + i18n.T("(unsupported)")
		}
		fmt.Fprintf(r.Stdout, "%-30s kv v%s%s\n", mt.Path, mt.Version, note)
	}
	return nil
}

func kvList(ctx context.Context, r Runner, c *api.Client, o *kvOpts, args []string) error {
	t, err := resolve(ctx, c, args[0], true)
	if err != nil {
		return err
	}
	entries, err := vault.ListPath(ctx, c, t.mount, t.path)
	if err != nil {
		return err
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		if e.IsFolder {
			names = append(names, e.Name+"/")
		} else {
			names = append(names, e.Name)
		}
	}
	if len(names) == 0 && t.path != "" {
		// KV has no real folders: a prefix with nothing under it doesn't exist.
		if isSecret, _ := vault.SecretExists(ctx, c, t.mount, t.path); isSecret {
			return fmt.Errorf(i18n.T("%s is a secret, not a folder (use 'kv get')"), t)
		}
		return fmt.Errorf(i18n.T("%s/: folder not found"), t)
	}
	if len(names) == 0 {
		fmt.Fprintln(r.Stderr, i18n.T("(%s is empty)", t))
	}
	if o.jsonOut {
		r.printJSON(names)
		return nil
	}
	for _, n := range names {
		fmt.Fprintln(r.Stdout, n)
	}
	return nil
}

func readExisting(ctx context.Context, c *api.Client, t kvTarget, version int) (*api.KVSecret, error) {
	s, err := vault.ReadSecret(ctx, c, t.mount, t.path, version)
	if errors.Is(err, api.ErrSecretNotFound) || (err == nil && s == nil) {
		return nil, fmt.Errorf(i18n.T("%s: secret not found"), t)
	}
	if err != nil {
		return nil, err
	}
	if s.Data == nil && s.VersionMetadata != nil && (s.VersionMetadata.Destroyed || !s.VersionMetadata.DeletionTime.IsZero()) {
		if s.VersionMetadata.Destroyed {
			return nil, fmt.Errorf(i18n.T("%s: version %d is destroyed; see 'kv versions' and read another with --version N"), t, s.VersionMetadata.Version)
		}
		return nil, fmt.Errorf(i18n.T("%s: version %d is deleted; see 'kv versions' and read another with --version N"), t, s.VersionMetadata.Version)
	}
	return s, nil
}

func kvGet(ctx context.Context, r Runner, c *api.Client, o *kvOpts, args []string) error {
	t, err := resolve(ctx, c, args[0], false)
	if err != nil {
		return err
	}
	s, err := readExisting(ctx, c, t, o.version)
	if err != nil {
		return err
	}
	if o.field != "" {
		v, ok := s.Data[o.field]
		if !ok {
			return fmt.Errorf(i18n.T("%s has no key %q"), t, o.field)
		}
		if str, isStr := v.(string); isStr {
			fmt.Fprintln(r.Stdout, str) // raw, even if it looks like JSON
		} else {
			fmt.Fprintln(r.Stdout, vault.DisplayValue(v))
		}
		return nil
	}
	version := 0
	if s.VersionMetadata != nil {
		version = s.VersionMetadata.Version
	}
	if o.jsonOut {
		r.printJSON(map[string]interface{}{"path": t.String(), "version": version, "data": s.Data})
		return nil
	}
	keys := make([]string, 0, len(s.Data))
	width := 0
	for k := range s.Data {
		keys = append(keys, k)
		if len(k) > width {
			width = len(k)
		}
	}
	sort.Strings(keys)
	fmt.Fprintf(r.Stderr, "%s (v%d)\n", t, version)
	for _, k := range keys {
		fmt.Fprintf(r.Stdout, "%-*s  %s\n", width, k, vault.DisplayValue(s.Data[k]))
	}
	return nil
}

// parsePairs turns key=value args into secret data. key=@file reads the
// file's contents verbatim (as a string, a trailing newline removed).
func parsePairs(pairs []string) (map[string]interface{}, error) {
	data := map[string]interface{}{}
	for _, p := range pairs {
		k, v, ok := strings.Cut(p, "=")
		if !ok || k == "" {
			return nil, fmt.Errorf(i18n.T("%q: expected key=value"), p)
		}
		if strings.HasPrefix(v, "@") {
			b, err := os.ReadFile(v[1:])
			if err != nil {
				return nil, fmt.Errorf(i18n.T("%s: %w"), k, err)
			}
			data[k] = strings.TrimSuffix(string(b), "\n")
			continue
		}
		data[k] = vault.ParseValue(v)
	}
	return data, nil
}

func kvPut(ctx context.Context, r Runner, c *api.Client, o *kvOpts, args []string) error {
	t, err := resolve(ctx, c, args[0], false)
	if err != nil {
		return err
	}
	if t.folder {
		return fmt.Errorf(i18n.T("%s/ is a folder; give a secret path (no trailing /)"), t)
	}
	data, err := parsePairs(args[1:])
	if err != nil {
		return err
	}
	if o.merge {
		s, err := vault.ReadSecret(ctx, c, t.mount, t.path, 0)
		if err != nil && !errors.Is(err, api.ErrSecretNotFound) {
			return err
		}
		if s != nil {
			for k, v := range s.Data {
				if _, set := data[k]; !set {
					data[k] = v
				}
			}
		}
	}
	s, err := vault.WriteSecret(ctx, c, t.mount, t.path, data)
	if err != nil {
		return err
	}
	version := 0
	if s != nil && s.VersionMetadata != nil {
		version = s.VersionMetadata.Version
	}
	if o.jsonOut {
		r.printJSON(map[string]interface{}{"path": t.String(), "version": version})
		return nil
	}
	r.step(i18n.T("saved %s as version %d (keys: %d)", t, version, len(data)))
	return nil
}

func kvVersions(ctx context.Context, r Runner, c *api.Client, o *kvOpts, args []string) error {
	t, err := resolve(ctx, c, args[0], false)
	if err != nil {
		return err
	}
	vs, err := vault.ListVersions(ctx, c, t.mount, t.path)
	if err != nil {
		return err
	}
	if o.jsonOut {
		type v struct {
			Version   int        `json:"version"`
			Created   time.Time  `json:"created_time"`
			Deleted   *time.Time `json:"deletion_time,omitempty"`
			Destroyed bool       `json:"destroyed"`
		}
		out := []v{}
		for _, x := range vs {
			item := v{Version: x.Version, Created: x.CreatedTime, Destroyed: x.Destroyed}
			if !x.DeletionTime.IsZero() {
				d := x.DeletionTime
				item.Deleted = &d
			}
			out = append(out, item)
		}
		r.printJSON(out)
		return nil
	}
	for _, x := range vs {
		state := ""
		switch {
		case x.Destroyed:
			state = i18n.T("destroyed")
		case !x.DeletionTime.IsZero():
			state = i18n.T("deleted %s", x.DeletionTime.Local().Format("2006-01-02 15:04"))
		}
		fmt.Fprintf(r.Stdout, "v%-4d %s  %s\n", x.Version, x.CreatedTime.Local().Format("2006-01-02 15:04:05"), state)
	}
	return nil
}

func kvMkdir(ctx context.Context, r Runner, c *api.Client, o *kvOpts, args []string) error {
	t, err := resolve(ctx, c, args[0], false)
	if err != nil {
		return err
	}
	if err := vault.CreateFolder(ctx, c, t.mount, t.path); err != nil {
		return err
	}
	r.step(i18n.T("created folder %s/ (with a %s placeholder)", t, vault.KeepFileName))
	return nil
}

// exists reports whether something is already at t: the secret itself, or
// for a folder, any secret underneath it.
func exists(ctx context.Context, c *api.Client, t kvTarget) (bool, error) {
	if t.folder {
		return vault.FolderHasContent(ctx, c, t.mount, t.path)
	}
	return vault.SecretExists(ctx, c, t.mount, t.path)
}

// checkSource makes sure src exists, and hints at the trailing "/" when a
// folder was given without it.
func checkSource(ctx context.Context, c *api.Client, src kvTarget) error {
	ok, err := exists(ctx, c, src)
	if err != nil {
		return err
	}
	if ok {
		return nil
	}
	if !src.folder {
		if isDir, _ := vault.FolderHasContent(ctx, c, src.mount, src.path); isDir {
			return fmt.Errorf(i18n.T("%s is a folder: add a trailing / (%s/) to work on the whole folder"), src, src)
		}
		return fmt.Errorf(i18n.T("%s: secret not found"), src)
	}
	return fmt.Errorf(i18n.T("%s/: folder not found or empty"), src)
}

func kvRename(ctx context.Context, r Runner, c *api.Client, o *kvOpts, args []string) error {
	src, err := resolve(ctx, c, args[0], false)
	if err != nil {
		return err
	}
	leaf := strings.Trim(strings.TrimSpace(args[1]), "/")
	if leaf == "" || strings.Contains(leaf, "/") {
		return fmt.Errorf(i18n.T("new name %q: give only the new last segment (no /); use mv to move elsewhere"), args[1])
	}
	dst := kvTarget{mount: src.mount, path: joinPath(parentPath(src.path), leaf), folder: src.folder}
	if dst.path == src.path {
		return errors.New(i18n.T("new name is the same as the current one"))
	}
	if err := checkSource(ctx, c, src); err != nil {
		return err
	}
	if err := refuseOverwrite(ctx, c, dst, o.force); err != nil {
		return err
	}
	if src.folder {
		err = vault.RenameFolder(ctx, c, src.mount, src.path, dst.path)
	} else {
		err = vault.RenameSecret(ctx, c, src.mount, src.path, dst.path)
	}
	if err != nil {
		return err
	}
	r.step(i18n.T("renamed %s → %s (new version history at the new path)", src, dst))
	return nil
}

func refuseOverwrite(ctx context.Context, c *api.Client, dst kvTarget, force bool) error {
	if force {
		return nil
	}
	taken, err := exists(ctx, c, dst)
	if err != nil {
		return err
	}
	if taken {
		if dst.folder {
			return fmt.Errorf(i18n.T("%s already has secrets in a folder; re-run with --force to overwrite (as new versions)"), dst)
		}
		return fmt.Errorf(i18n.T("%s already has a secret; re-run with --force to overwrite (as new versions)"), dst)
	}
	return nil
}

func kvCopyMove(kind string) func(context.Context, Runner, *api.Client, *kvOpts, []string) error {
	return func(ctx context.Context, r Runner, c *api.Client, o *kvOpts, args []string) error {
		src, err := resolve(ctx, c, args[0], false)
		if err != nil {
			return err
		}
		dir, err := resolve(ctx, c, args[1], true)
		if err != nil {
			return err
		}
		dst := kvTarget{mount: dir.mount, path: joinPath(dir.path, lastSegment(src.path)), folder: src.folder}
		if src.mount == dst.mount && (dst.path == src.path || (src.folder && strings.HasPrefix(dst.path, src.path+"/"))) {
			if kind == "move" {
				return fmt.Errorf(i18n.T("can't move %s into itself or one of its own subfolders"), src)
			}
			return fmt.Errorf(i18n.T("can't copy %s into itself or one of its own subfolders"), src)
		}
		if err := checkSource(ctx, c, src); err != nil {
			return err
		}
		if err := refuseOverwrite(ctx, c, dst, o.force); err != nil {
			return err
		}
		switch {
		case src.folder && kind == "move":
			err = vault.MoveFolder(ctx, c, src.mount, src.path, dst.mount, dst.path)
		case src.folder:
			err = vault.CopyFolder(ctx, c, src.mount, src.path, dst.mount, dst.path)
		case kind == "move":
			err = vault.MoveSecret(ctx, c, src.mount, src.path, dst.mount, dst.path)
		default:
			err = vault.CopySecret(ctx, c, src.mount, src.path, dst.mount, dst.path)
		}
		if err != nil {
			return err
		}
		slash := ""
		if src.folder {
			slash = "/"
		}
		if kind == "move" {
			r.step(i18n.T("moved %s → %s", src.String()+slash, dst.String()+slash))
		} else {
			r.step(i18n.T("copied %s → %s", src.String()+slash, dst.String()+slash))
		}
		return nil
	}
}

func kvDelete(ctx context.Context, r Runner, c *api.Client, o *kvOpts, args []string) error {
	t, err := resolve(ctx, c, args[0], false)
	if err != nil {
		return err
	}
	if t.folder {
		return errors.New(i18n.T("folder delete isn't supported (on purpose); delete the secrets inside one by one"))
	}
	if err := checkSource(ctx, c, t); err != nil {
		return err
	}
	if err := vault.DeleteLatestVersion(ctx, c, t.mount, t.path); err != nil {
		return err
	}
	r.step(i18n.T("soft-deleted the latest version of %s (recoverable with Vault's undelete)", t))
	return nil
}

func kvDestroy(ctx context.Context, r Runner, c *api.Client, o *kvOpts, args []string) error {
	t, err := resolve(ctx, c, args[0], false)
	if err != nil {
		return err
	}
	if t.folder {
		return errors.New(i18n.T("folder destroy isn't supported (on purpose); destroy the secrets inside one by one"))
	}
	ok, err := vault.SecretExists(ctx, c, t.mount, t.path)
	if err != nil {
		return err
	}
	if !ok {
		// A secret whose latest version is soft-deleted reads as not found
		// but still has metadata worth destroying; check the history.
		if vs, verr := vault.ListVersions(ctx, c, t.mount, t.path); verr != nil || len(vs) == 0 {
			return fmt.Errorf(i18n.T("%s: secret not found"), t)
		}
	}
	if err := vault.DeleteMetadata(ctx, c, t.mount, t.path); err != nil {
		return err
	}
	r.step(i18n.T("destroyed %s and all of its versions", t))
	return nil
}
