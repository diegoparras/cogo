// Command cogo is the thin terminal face over internal/core. It validates
// core against a real vault. The MCP server face (later) is the same binary.
package main

import (
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/diegoparras/cogo/internal/agentsmd"
	"github.com/diegoparras/cogo/internal/contra"
	"github.com/diegoparras/cogo/internal/core"
	"github.com/diegoparras/cogo/internal/gancho"
)

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}
	args := os.Args[2:]
	var err error
	switch os.Args[1] {
	case "init":
		err = cmdInit(args)
	case "add":
		err = cmdAdd(args)
	case "pack":
		err = cmdPack(args)
	case "search":
		err = cmdSearch(args)
	case "stale":
		err = cmdStale(args)
	case "verify":
		err = cmdVerify(args)
	case "run":
		err = cmdRun(args)
	case "importar":
		err = cmdImportar(args)
	case "recibos":
		err = cmdRecibos(args)
	case "veredicto":
		err = cmdVeredicto(args)
	case "purgar":
		err = cmdPurgar(args)
	case "sync":
		err = cmdSync(args)
	case "lint":
		err = cmdLint(args)
	case "health":
		err = cmdHealth(args)
	case "hook":
		os.Exit(cmdHook(args))
	case "serve":
		err = cmdServe(args)
	case "sellar":
		err = cmdSellar(args)
	case "sellos":
		err = cmdVerificarSellos(args)
	case "agents":
		err = cmdAgents(args)
	case "mcpb":
		err = cmdMCPB(args)
	case "install":
		err = cmdInstall(args)
	case "portero":
		err = cmdPortero(args)
	case "precios":
		err = cmdPrecios(args)
	case "-h", "--help", "help":
		usage()
		return
	default:
		fmt.Fprintf(os.Stderr, "cogo: unknown command %q\n\n", os.Args[1])
		usage()
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "cogo:", err)
		os.Exit(1)
	}
}

func usage() {
	fmt.Fprint(os.Stderr, `cogo — the memory layer with computed confidence

usage: cogo <command> [flags] [args]

commands:
  init                 create a vault (index.md, log.md)
  precios tokedex      bring model prices, with source and date, from the Tokedex catalog
                       (Artificial Analysis) into .cogo/precios.json; never overwrites yours
  portero config       print the agentgateway config for your tools (-vault, -puerto 3000);
                       COGO_PORTERO_ADDR says where COGO listens for it
  add [file.md]        validate, color and store a note (stdin if no file)
  importar <raiz>      cold start: turn CLAUDE.md, AGENTS.md, README and docs/ into
                       yellow notes anchored to file:line (-project required; -dry to preview);
                       -memoria claude,codex adds the agents' own memory, dated when written
  pack <query...>      print a budgeted, color-aware context digest
  search <query...>    list matching notes: color · id · summary
  stale                list notes that are stale or expiring soon
  verify <id>          mark a note's check passed, re-date and re-color (a declaration)
  run <id> <check>     EXECUTE a check from .cogo/runner.yaml here, where the code lives:
                       the only path to 'verified'. Then 'sync' pushes it to the hosted COGO
  sync                 push the runner's executions to a hosted COGO (-url, admin -token)
  recibos              the receipts: what the agent knew at each authorize (-ultimo, -id, -accion, -desde,
                       -balance: what COGO avoided, per the human's verdicts)
  veredicto <id> bien|mal   say whether COGO was right on that receipt (-nota why)
  purgar <id>          delete for real: the trashed note, the runner's stdout/stderr in the
                       journal, and artifacts nobody cites. Breaks the chain ON PURPOSE and
                       leaves a Purged event saying so (-motivo why)
  lint                 deterministic checks + (optional) LLM contradiction scan
  serve                run as an MCP server over stdio (any LLM connects); -http for HTTP.
                       -perfil simple (5 tools: pack, capture, gap, authorize, recall),
                       completo (14, the default) or todo (16, adds the guard and xray x-rays)
  sellar               publish the journal head so history can be proven later
  sellos               check every published seal against today's journal
  agents               print an AGENTS.md/CLAUDE.md that teaches an agent the COGO protocol
  install              wire COGO into an agent's .mcp.json (stdio by default, or --http);
                       --hooks also writes .claude/settings.local.json so Claude Code
                       calls COGO by itself (pack on start, authorize before acting);
                       -agent codex writes .codex/config.toml and .codex/hooks.json;
                       -agent cursor writes .cursor/mcp.json and .cursor/hooks.json;
                       --via-mcp makes the hooks call the server's tools, no binary
  mcpb                 package a cogo binary as a .mcpb bundle for Claude Desktop
                       (-binario, -os, -arch, -version, -o)
  hook                 what those hooks run: session-start | pre-tool | post-tool (reads stdin);
                       what COGO does not authorize goes to the person where the harness
                       can ask (-decide cogo always blocks); -formato codex|cursor

common flags:
  -vault <dir>         vault directory (default $COGO_VAULT or ./vault)

put flags before positional args:  cogo pack -project fisherboy redis
`)
}

// --- shared helpers ---

func vaultFlag(fs *flag.FlagSet) *string {
	def := os.Getenv("COGO_VAULT")
	if def == "" {
		def = "vault"
	}
	return fs.String("vault", def, "vault directory")
}

// conVault se llama después de parsear los flags de un subcomando, y es donde se
// enchufan los parámetros del vault. Está separado de vaultFlag porque el valor
// del flag no existe hasta después de Parse: declarar y resolver son dos
// momentos distintos.
func conVault(dir *string) string {
	engancharEscrituras()
	instalarParametros(*dir)
	return *dir
}

func today() core.Date {
	n := time.Now()
	return core.NewDate(n.Year(), n.Month(), n.Day())
}

// resolveToday lets read-only commands pin the date for reproducible output.
func resolveToday(override string) (core.Date, error) {
	if override == "" {
		return today(), nil
	}
	return core.ParseDate(override)
}

func colorTag(c core.Color) string { return "[" + c.String() + "]" }

func sortedIDs(vault map[string]*core.Note) []string {
	ids := make([]string, 0, len(vault))
	for id := range vault {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// regenIndex rewrites index.md as a one-line-per-note catalog (§10).
func regenIndex(dir string, vault map[string]*core.Note) error {
	verdicts := core.EvaluateVault(vault, nil, today())
	var b strings.Builder
	b.WriteString("# COGO vault index\n\nOne line per note · regenerated by cogo.\n\n")
	for _, id := range sortedIDs(vault) {
		n := vault[id]
		v := verdicts[id]
		stale := v.StaleAt.String()
		if stale == "" {
			stale = "—"
		}
		fmt.Fprintf(&b, "- %s `%s` (%s/%s) stale_at:%s\n", colorTag(v.Color), id, n.Type, n.Project, stale)
	}
	return os.WriteFile(filepath.Join(dir, "index.md"), []byte(b.String()), 0o644)
}

// appendLog adds one grep-friendly line to the append-only log.md (§10).
func appendLog(dir, msg string) error {
	f, err := os.OpenFile(filepath.Join(dir, "log.md"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = fmt.Fprintf(f, "- %s %s\n", time.Now().UTC().Format(time.RFC3339), msg)
	return err
}

// --- commands ---

func cmdInit(args []string) error {
	fs := flag.NewFlagSet("init", flag.ExitOnError)
	dir := vaultFlag(fs)
	_ = fs.Parse(args)
	conVault(dir)

	if err := os.MkdirAll(*dir, 0o755); err != nil {
		return err
	}
	if idx := filepath.Join(*dir, "index.md"); !exists(idx) {
		if err := os.WriteFile(idx, []byte("# COGO vault index\n\nOne line per note · regenerated by cogo.\n"), 0o644); err != nil {
			return err
		}
	}
	if lg := filepath.Join(*dir, "log.md"); !exists(lg) {
		if err := os.WriteFile(lg, []byte("# COGO log\n"), 0o644); err != nil {
			return err
		}
	}
	fmt.Printf("initialized vault at %s\n", *dir)
	return nil
}

func cmdAdd(args []string) error {
	fs := flag.NewFlagSet("add", flag.ExitOnError)
	dir := vaultFlag(fs)
	force := fs.Bool("force", false, "overwrite even a note that is currently green")
	_ = fs.Parse(args)
	conVault(dir)

	var data []byte
	var err error
	if rest := fs.Args(); len(rest) == 0 || rest[0] == "-" {
		data, err = io.ReadAll(os.Stdin)
	} else {
		data, err = os.ReadFile(rest[0])
	}
	if err != nil {
		return err
	}

	note, err := core.ParseNote(data)
	if err != nil {
		return err
	}
	if note.Type == "" {
		return fmt.Errorf("note %q is missing required field: type", note.ID)
	}

	vault, err := core.LoadVault(*dir)
	if err != nil {
		return err
	}

	// Never silently overwrite a green note (§1, §8).
	existing, has := vault[note.ID]
	if has {
		if ev := core.Evaluate(existing, vault, nil, today()); ev.Color == core.Green && !*force {
			return fmt.Errorf("note %q is currently green; refusing to overwrite without -force", note.ID)
		}
	}

	vault[note.ID] = note
	v := core.Evaluate(note, vault, nil, today())
	note.Apply(v)

	path := filepath.Join(*dir, note.ID+".md")
	if has && existing.Path != "" {
		path = existing.Path
	}
	if err := core.WriteNoteFile(path, note); err != nil {
		return err
	}
	if err := regenIndex(*dir, vault); err != nil {
		return err
	}
	if err := appendLog(*dir, fmt.Sprintf("add %s %s — %s", note.ID, v.Color, v.Reason)); err != nil {
		return err
	}
	fmt.Printf("%s %s — %s\n", colorTag(v.Color), note.ID, v.Reason)
	return nil
}

func cmdPack(args []string) error {
	fs := flag.NewFlagSet("pack", flag.ExitOnError)
	dir := vaultFlag(fs)
	project := fs.String("project", "", "filter by project")
	budget := fs.Int("budget", 0, "approx token budget (0 = unlimited)")
	todayStr := fs.String("today", "", "pin the date as YYYY-MM-DD (default: real today)")
	_ = fs.Parse(args)
	conVault(dir)

	t, err := resolveToday(*todayStr)
	if err != nil {
		return err
	}
	vault, err := core.LoadVault(*dir)
	if err != nil {
		return err
	}
	p := core.BuildPack(vault, nil, core.PackOptions{
		Query:   strings.Join(fs.Args(), " "),
		Project: *project,
		Budget:  *budget,
		Today:   t,
	})
	fmt.Print(p.Markdown)
	return nil
}

func cmdSearch(args []string) error {
	fs := flag.NewFlagSet("search", flag.ExitOnError)
	dir := vaultFlag(fs)
	project := fs.String("project", "", "filter by project")
	limit := fs.Int("limit", 0, "max results (0 = all)")
	todayStr := fs.String("today", "", "pin the date as YYYY-MM-DD")
	_ = fs.Parse(args)
	conVault(dir)

	t, err := resolveToday(*todayStr)
	if err != nil {
		return err
	}
	vault, err := core.LoadVault(*dir)
	if err != nil {
		return err
	}
	hits := core.Search(vault, nil, strings.Join(fs.Args(), " "), *project, t, *limit, false)
	if len(hits) == 0 {
		fmt.Println("no matching notes")
		return nil
	}
	for _, h := range hits {
		marca := ""
		if h.Latent {
			marca = " · latente" // fuera del pack; abrirla la devuelve
		}
		fmt.Printf("%-9s %-28s %s%s\n", colorTag(h.Color), h.ID, h.Summary, marca)
	}
	return nil
}

// cmdAgents emits the bootstrap file (AGENTS.md/CLAUDE.md) that teaches a coding
// agent the COGO protocol and how to connect. --digest embeds a static snapshot
// of the current green/yellow notes for an agent that can't speak MCP.
func cmdAgents(args []string) error {
	fs := flag.NewFlagSet("agents", flag.ExitOnError)
	dir := vaultFlag(fs)
	claude := fs.Bool("claude", false, "name it CLAUDE.md (Claude Code) instead of AGENTS.md")
	httpURL := fs.String("http", "", "MCP-over-HTTP endpoint for the connection snippet (else a stdio snippet)")
	digest := fs.Bool("digest", false, "embed a static snapshot of the current green/yellow notes")
	out := fs.String("o", "", "write to this file instead of stdout")
	todayStr := fs.String("today", "", "pin the date as YYYY-MM-DD")
	_ = fs.Parse(args)
	conVault(dir)

	name := "AGENTS.md"
	if *claude {
		name = "CLAUDE.md"
	}
	opts := agentsmd.Options{Filename: name, HTTPURL: *httpURL, Vault: *dir}
	if *httpURL == "" {
		if exe, err := os.Executable(); err == nil {
			opts.Binary = exe
		}
	}
	if *digest {
		t, err := resolveToday(*todayStr)
		if err != nil {
			return err
		}
		vault, err := core.LoadVault(*dir)
		if err != nil {
			return err
		}
		core.ResolveEvidence(vault, core.LoadEvidenceRoots(*dir))
		verdicts := core.EvaluateVault(vault, contra.Open(*dir).OpenNoteSet(), t)
		items := make([]agentsmd.DigestItem, 0, len(vault))
		for id, n := range vault {
			if n.Status != "" {
				continue // skip archived/retracted — the snapshot is the live memory
			}
			items = append(items, agentsmd.DigestItem{Color: verdicts[id].Color.String(), ID: id, Claim: core.Claim(n)})
		}
		sort.Slice(items, func(i, j int) bool { return items[i].ID < items[j].ID })
		opts.Digest = agentsmd.RenderDigest(items)
		opts.Date = t.String()
	}
	md := agentsmd.Generate(opts)
	if *out != "" {
		if err := os.WriteFile(*out, []byte(md), 0o644); err != nil {
			return err
		}
		fmt.Fprintf(os.Stderr, "wrote %s\n", *out)
		return nil
	}
	fmt.Print(md)
	return nil
}

// cmdInstall wires COGO into an agent's .mcp.json — stdio (this binary + vault)
// by default, or a remote HTTP endpoint with --http (+ optional --token). It
// MERGES into an existing .mcp.json, preserving any other servers already there.
func cmdInstall(args []string) error {
	fs := flag.NewFlagSet("install", flag.ExitOnError)
	dir := vaultFlag(fs)
	httpURL := fs.String("http", "", "remote MCP endpoint (HTTP); default = local stdio using this binary")
	token := fs.String("token", "", "Bearer token for the HTTP endpoint (optional)")
	name := fs.String("name", "cogo", "server key under mcpServers")
	out := fs.String("o", ".mcp.json", "path to the .mcp.json to write/merge")
	claude := fs.Bool("claude", false, "also drop a CLAUDE.md with the COGO protocol next to it")
	hooks := fs.Bool("hooks", false, "also write .claude/settings.local.json with the hooks that make Claude Code call COGO by itself")
	project := fs.String("project", "", "project for the hooks (pack on start, support lookup)")
	minima := fs.String("minima", "costly", "hooks: lowest action class that asks COGO before running (reversible|costly|irreversible)")
	agente := fs.String("agent", "claude", "which agent to wire: claude|codex|cursor")
	viaMCP := fs.Bool("via-mcp", false, "hooks call COGO's MCP tools directly instead of the cogo binary (Claude Code ≥ 2.1.118, Codex ≥ 0.148); needs --http")
	sinPreguntar := fs.Bool("sin-preguntar", false, "hooks always block what COGO does not authorize, instead of letting the person decide (for unattended runs)")
	_ = fs.Parse(args)
	conVault(dir)

	bin, err := os.Executable()
	if err != nil {
		bin = "cogo"
	}
	vabs, _ := filepath.Abs(*dir)

	if *viaMCP {
		if *httpURL == "" {
			return fmt.Errorf("-via-mcp necesita -http: los hooks llaman al servidor, no al binario")
		}
		if *agente == "cursor" {
			return fmt.Errorf("-via-mcp: Cursor no tiene hooks que llamen a una tool MCP; usá los de comando")
		}
	}
	p := pedidoInstall{
		Conf: *out, Nombre: *name, Bin: bin, Vault: vabs, URL: *httpURL, Token: *token,
		Proyecto: *project, Minima: *minima, Hooks: *hooks, ViaMCP: *viaMCP,
	}
	if *sinPreguntar {
		p.Decide = "cogo"
	}
	switch *agente {
	case "claude":
	case "codex":
		if p.Conf == ".mcp.json" {
			p.Conf = filepath.Join(".codex", "config.toml")
		}
		return instalarCodex(p)
	case "cursor":
		if p.Conf == ".mcp.json" {
			p.Conf = filepath.Join(".cursor", "mcp.json")
		}
		return instalarCursor(p)
	default:
		return fmt.Errorf("-agent %q: tiene que ser claude, codex o cursor", *agente)
	}

	server := map[string]any{"command": bin, "args": []any{"serve", "-vault", vabs}}
	mode := "stdio"
	if *httpURL != "" {
		mode = "http"
		server = map[string]any{"type": "http", "url": *httpURL}
		if *token != "" {
			server["headers"] = map[string]any{"Authorization": "Bearer " + *token}
		}
	}

	if err := mezclarMcpServers(*out, *name, server); err != nil {
		return err
	}
	fmt.Fprintf(os.Stderr, "cogo: wired %q → mcpServers.%s (%s)\n", *out, *name, mode)

	if *claude {
		p := filepath.Join(filepath.Dir(*out), "CLAUDE.md")
		md := agentsmd.Generate(agentsmd.Options{Filename: "CLAUDE.md", HTTPURL: *httpURL, Binary: bin, Vault: vabs})
		if err := os.WriteFile(p, []byte(md), 0o644); err != nil {
			return err
		}
		fmt.Fprintf(os.Stderr, "cogo: wrote %s\n", p)
	}
	if *hooks {
		// La ruta del binario es de esta máquina, y el token es secreto: va al
		// .local, que Claude Code carga igual y no se commitea.
		ruta := filepath.Join(filepath.Dir(*out), ".claude", "settings.local.json")
		previo, _ := os.ReadFile(ruta)
		var b []byte
		if *viaMCP {
			b, err = gancho.SettingsMCP(previo, p.viaMCP())
		} else {
			b, err = gancho.Settings(previo, p.comando())
		}
		if err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(ruta), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(ruta, b, 0o600); err != nil {
			return err
		}
		avisarHooks(ruta, "Claude Code", p)
	}
	fmt.Fprintln(os.Stderr, "  reiniciá tu agente para que tome la config.")
	return nil
}

func cmdStale(args []string) error {
	fs := flag.NewFlagSet("stale", flag.ExitOnError)
	dir := vaultFlag(fs)
	within := fs.Int("within", 30, "also list notes going stale within N days")
	todayStr := fs.String("today", "", "pin the date as YYYY-MM-DD")
	_ = fs.Parse(args)
	conVault(dir)

	t, err := resolveToday(*todayStr)
	if err != nil {
		return err
	}
	vault, err := core.LoadVault(*dir)
	if err != nil {
		return err
	}
	verdicts := core.EvaluateVault(vault, nil, t)

	type row struct {
		id, status, typ string
		stale           core.Date
		color           core.Color
	}
	var rows []row
	for id, n := range vault {
		v := verdicts[id]
		if v.StaleAt.IsZero() { // mistakes and undated notes don't decay
			continue
		}
		days := int(v.StaleAt.Time().Sub(t.Time()).Hours() / 24)
		switch {
		case days < 0:
			rows = append(rows, row{id, "stale", n.Type, v.StaleAt, v.Color})
		case days <= *within:
			rows = append(rows, row{id, "soon", n.Type, v.StaleAt, v.Color})
		}
	}
	if len(rows) == 0 {
		fmt.Println("nothing stale or expiring soon")
		return nil
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].stale.Before(rows[j].stale) })
	for _, r := range rows {
		fmt.Printf("%-6s %-9s %s  %-28s %s\n", r.status, colorTag(r.color), r.stale, r.id, r.typ)
	}
	return nil
}

func cmdVerify(args []string) error {
	fs := flag.NewFlagSet("verify", flag.ExitOnError)
	dir := vaultFlag(fs)
	reanchor := fs.Bool("reanchor", false, "confirmá que comprobaste la afirmación contra el contenido ACTUAL de la evidencia que cambió")
	_ = fs.Parse(args)
	conVault(dir)
	rest := fs.Args()
	if len(rest) != 1 {
		return fmt.Errorf("usage: cogo verify <id>")
	}
	id := rest[0]

	vault, err := core.LoadVault(*dir)
	if err != nil {
		return err
	}
	note, ok := vault[id]
	if !ok {
		return fmt.Errorf("no note with id %q", id)
	}

	// Revalidar: se declara que el check pasa, con fecha de hoy. Queda asentado
	// como declaración; solo el runner interno produce `executed`.
	if err := core.Verificar(note, core.LoadEvidenceRoots(*dir), today(), core.Verificacion{
		Por:      "cli",
		Reanclar: *reanchor,
	}); err != nil {
		return err
	}
	path := note.Path
	if path == "" {
		path = filepath.Join(*dir, id+".md")
	}
	// La misma escritura que la tool MCP y el visor: hoy la CLI evalúa con el
	// motor anterior, pero si mañana instala el de eventos, el color tiene que
	// seguir pidiéndose después de escribir.
	v, err := core.EscribirConColor(path, note, vault, nil, today())
	if err != nil {
		return err
	}
	if err := regenIndex(*dir, vault); err != nil {
		return err
	}
	if err := appendLog(*dir, fmt.Sprintf("verify %s %s", id, v.Color)); err != nil {
		return err
	}
	fmt.Printf("%s %s — %s\n", colorTag(v.Color), id, v.Reason)
	return nil
}
