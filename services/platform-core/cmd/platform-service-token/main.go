package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"henukit.dev/platform-core/internal/servicetoken"
)

func main() {
	if err := run(context.Background(), os.Args[1:], os.Stdout, os.Stderr); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return
		}
		fmt.Fprintln(os.Stderr, err.Error())
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" || args[0] == "help" {
		printUsage(stderr)
		if len(args) == 0 {
			return errors.New("subcommand required: mint, list, revoke, or scopes")
		}
		return flag.ErrHelp
	}
	switch args[0] {
	case "mint":
		return runMint(ctx, args[1:], stdout, stderr)
	case "list":
		return runList(ctx, args[1:], stdout, stderr)
	case "revoke":
		return runRevoke(ctx, args[1:], stdout, stderr)
	case "scopes":
		return runScopes(args[1:], stdout, stderr)
	default:
		printUsage(stderr)
		return fmt.Errorf("unknown subcommand %q (expected mint, list, revoke, or scopes)", args[0])
	}
}

func printUsage(w io.Writer) {
	fmt.Fprintln(w, "Usage: platform-service-token <mint|list|revoke|scopes> [flags]")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "Reads PLATFORM_CORE_DATABASE_URL from the environment (not required for scopes).")
	fmt.Fprintln(w, "Subcommands:")
	fmt.Fprintln(w, "  mint    Mint a scoped platform service token (prints plaintext hkst_... once to stdout)")
	fmt.Fprintln(w, "  list    List platform service token metadata (supports --product and --include-revoked)")
	fmt.Fprintln(w, "  revoke  Revoke a platform service token immediately by --id or --name")
	fmt.Fprintln(w, "  scopes  List registered platform service token scopes and rollout status")
}

func openPool(ctx context.Context) (*pgxpool.Pool, error) {
	databaseURL := strings.TrimSpace(os.Getenv("PLATFORM_CORE_DATABASE_URL"))
	if databaseURL == "" {
		return nil, errors.New("PLATFORM_CORE_DATABASE_URL is required")
	}
	pool, err := pgxpool.New(ctx, databaseURL)
	if err != nil {
		return nil, errors.New("database initialization failed")
	}
	return pool, nil
}

func runMint(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("mint", flag.ContinueOnError)
	fs.SetOutput(stderr)
	name := fs.String("name", "", "unique token slug (e.g. owner-automation)")
	actorUserID := fs.String("actor-user-id", "", "bound Platform Core operator user UUID")
	operatorLabel := fs.String("operator-label", "", "human-readable operator label (defaults to --name)")
	scopesRaw := fs.String("scopes", "", "comma-separated enabled platform scopes (see 'scopes --enabled-only')")
	ttlDays := fs.Int("ttl-days", servicetoken.DefaultTTLDays, "token lifetime in days (1-365)")
	jsonOut := fs.Bool("json", false, "output JSON containing token metadata and one-time plaintext_token")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 {
		return errors.New("mint accepts flags only, no positional arguments")
	}

	var scopes []string
	for _, part := range strings.Split(*scopesRaw, ",") {
		if trimmed := strings.TrimSpace(part); trimmed != "" {
			scopes = append(scopes, trimmed)
		}
	}
	if !servicetoken.ValidName(strings.TrimSpace(*name)) {
		return errors.New("invalid --name: use lowercase alphanumeric slug (3-64 chars)")
	}
	if _, err := servicetoken.NormalizeEnabledScopes(scopes); err != nil {
		return err
	}

	pool, err := openPool(ctx)
	if err != nil {
		return err
	}
	defer pool.Close()

	res, err := servicetoken.Mint(ctx, pool, servicetoken.MintInput{
		Name:          *name,
		ActorUserID:   *actorUserID,
		OperatorLabel: *operatorLabel,
		Scopes:        scopes,
		TTLDays:       *ttlDays,
	})
	if err != nil {
		return fmt.Errorf("mint failed: %w", err)
	}
	if *jsonOut {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(res)
	}
	// Print plaintext token strictly once to stdout; metadata goes to stderr so
	// callers can safely capture stdout into a 0600 token file.
	fmt.Fprintln(stdout, res.Plaintext)
	fmt.Fprintf(stderr, "minted platform service token id=%s name=%s prefix=%s actor_user_id=%s scopes=%s expires_at=%s\n",
		res.Token.ID, res.Token.Name, res.Token.TokenPrefix, res.Token.ActorUserID,
		strings.Join(res.Token.Scopes, ","), res.Token.ExpiresAt.Format(time.RFC3339))
	return nil
}

func runList(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("list", flag.ContinueOnError)
	fs.SetOutput(stderr)
	product := fs.String("product", "", "filter tokens by owning product key (e.g. quizcraft)")
	includeRevoked := fs.Bool("include-revoked", false, "include revoked tokens")
	jsonOut := fs.Bool("json", false, "output JSON array")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 {
		return errors.New("list accepts flags only, no positional arguments")
	}
	pool, err := openPool(ctx)
	if err != nil {
		return err
	}
	defer pool.Close()

	items, err := servicetoken.List(ctx, pool, servicetoken.ListFilter{
		Product:        *product,
		IncludeRevoked: *includeRevoked,
	})
	if err != nil {
		return fmt.Errorf("list failed: %w", err)
	}
	if *jsonOut {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(items)
	}
	tw := tabwriter.NewWriter(stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "ID\tNAME\tPREFIX\tACTOR_USER_ID\tOPERATOR_LABEL\tSCOPES\tEXPIRES_AT\tLAST_USED_AT\tREVOKED_AT")
	for _, item := range items {
		lastUsed := "-"
		if item.LastUsedAt != nil {
			lastUsed = item.LastUsedAt.Format(time.RFC3339)
		}
		revoked := "-"
		if item.RevokedAt != nil {
			revoked = item.RevokedAt.Format(time.RFC3339)
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\n",
			item.ID, item.Name, item.TokenPrefix, item.ActorUserID, item.OperatorLabel,
			strings.Join(item.Scopes, ","), item.ExpiresAt.Format(time.RFC3339), lastUsed, revoked)
	}
	return tw.Flush()
}

func runRevoke(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("revoke", flag.ContinueOnError)
	fs.SetOutput(stderr)
	id := fs.String("id", "", "token UUID to revoke")
	name := fs.String("name", "", "token slug name to revoke")
	reason := fs.String("reason", "operator_revoked", "revocation reason")
	jsonOut := fs.Bool("json", false, "output JSON result")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 {
		return errors.New("revoke accepts flags only, no positional arguments")
	}
	if (strings.TrimSpace(*id) == "") == (strings.TrimSpace(*name) == "") {
		return errors.New("revoke requires exactly one of --id or --name")
	}

	pool, err := openPool(ctx)
	if err != nil {
		return err
	}
	defer pool.Close()

	res, err := servicetoken.Revoke(ctx, pool, servicetoken.RevokeInput{
		ID:     *id,
		Name:   *name,
		Reason: *reason,
	})
	if err != nil {
		return fmt.Errorf("revoke failed: %w", err)
	}
	if *jsonOut {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(res)
	}
	fmt.Fprintf(stdout, "revoked platform service token id=%s name=%s changed=%t\n", res.Token.ID, res.Token.Name, res.Changed)
	return nil
}

func runScopes(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("scopes", flag.ContinueOnError)
	fs.SetOutput(stderr)
	enabledOnly := fs.Bool("enabled-only", false, "show only currently enabled scopes")
	jsonOut := fs.Bool("json", false, "output JSON array")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 {
		return errors.New("scopes accepts flags only, no positional arguments")
	}
	specs := servicetoken.RegisteredScopes(*enabledOnly)
	if *jsonOut {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(specs)
	}
	tw := tabwriter.NewWriter(stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "SCOPE\tPRODUCT\tPERMISSION\tRESOURCE\tENABLED\tDESCRIPTION")
	for _, spec := range specs {
		res := "-"
		if spec.ResourceType != "" {
			res = spec.ResourceType
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%t\t%s\n",
			spec.Scope, spec.ProductKey, spec.PermissionKey, res, spec.Enabled, spec.Description)
	}
	return tw.Flush()
}
