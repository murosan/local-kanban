package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/murosan/local-kanban/pkg/api"
	"github.com/murosan/local-kanban/pkg/cache"
	"github.com/murosan/local-kanban/pkg/lexorank"
	"github.com/murosan/local-kanban/pkg/markdown"
	"github.com/murosan/local-kanban/pkg/mcp"
	"github.com/murosan/local-kanban/pkg/model"
	"github.com/murosan/local-kanban/pkg/search"
	"github.com/murosan/local-kanban/pkg/ui"

	"github.com/go-chi/cors"
)

const version = "1.0.0"

func main() {
	if len(os.Args) < 2 {
		printUsage()
		os.Exit(0)
	}

	cmd := os.Args[1]
	args := os.Args[2:]

	switch cmd {
	case "start", "server":
		if err := runStart(args); err != nil {
			log.Fatalf("Server stopped: %v", err)
		}
	case "add":
		runAdd(args)
	case "mcp":
		runMCP(args)
	case "version", "-v", "--version":
		fmt.Printf("LocalKanban version %s\n", version)
	case "help", "-h", "--help":
		printUsage()
	default:
		if strings.HasPrefix(cmd, "-") {
			if err := runStart(os.Args[1:]); err != nil {
				log.Fatalf("Server stopped: %v", err)
			}
		} else {
			fmt.Fprintf(os.Stderr, "Unknown command: %s\n\n", cmd)
			printUsage()
			os.Exit(1)
		}
	}
}

func printUsage() {
	fmt.Printf(`LocalKanban - Local-First AI-Native Kanban Tool (v%s)

Usage:
  localkanban <command> [options]

Commands:
  start           Start the LocalKanban Web UI and REST API server
  add <title>     Add a new card directly from the CLI
  mcp             Run MCP (Model Context Protocol) server in STDIO mode
  version         Show version information
  help            Show this help message

Options for 'start':
  --host <addr>      Host address to listen on (default: 127.0.0.1 or $HOST)
  --port <port>      Port number to listen on (default: 3737 or $PORT)
  --cards-dir <dir>  Path to cards directory (default: ./cards or $CARDS_DIR)
  Environment:       CORS_ALLOWED_ORIGINS (comma-separated allowed CORS origins; overrides default localhost)

Options for 'add':
  --status <col>     Target status column ID (default: col-todo)
  --tags <tag,tag>   Comma-separated list of tags
  --desc <content>   Markdown content / description for the card
  --cards-dir <dir>  Path to cards directory (default: ./cards or $CARDS_DIR)

Options for 'mcp':
  --cards-dir <dir>  Path to cards directory (default: ./cards or $CARDS_DIR)
`, version)
}

func getDefaultCardsDir() string {
	if dir := os.Getenv("CARDS_DIR"); dir != "" {
		return dir
	}
	return "./cards"
}

func initStoreWithCache(
	cardsDir string,
	logCacheWarning bool,
) (*markdown.Store, *cache.SQLiteCache, func()) {
	store, err := markdown.NewStore(cardsDir)
	if err != nil {
		log.Fatalf("Failed to initialize store: %v", err)
	}

	dbPath := filepath.Join(cardsDir, ".local_cache.db")
	sqliteCache, err := cache.NewSQLiteCache(dbPath)
	if err != nil {
		if logCacheWarning {
			log.Printf("Warning: Failed to initialize SQLite Cache: %v", err)
		}
		return store, nil, func() {}
	}

	store.SetCache(sqliteCache)
	cleanup := func() { _ = sqliteCache.Close() }
	return store, sqliteCache, cleanup
}

func runStart(args []string) error {
	fs := flag.NewFlagSet("start", flag.ExitOnError)

	defaultHost := os.Getenv("HOST")
	if defaultHost == "" {
		defaultHost = "127.0.0.1"
	}
	defaultPort := os.Getenv("PORT")
	if defaultPort == "" {
		defaultPort = "3737"
	}

	host := fs.String("host", defaultHost, "Host address to listen on")
	port := fs.String("port", defaultPort, "Port number to listen on")
	cardsDir := fs.String(
		"cards-dir",
		getDefaultCardsDir(),
		"Directory to store card markdown files",
	)

	_ = fs.Parse(args)

	store, sqliteCache, cleanup := initStoreWithCache(*cardsDir, true)
	defer cleanup()

	cards, err := store.GetAllCards()
	if err == nil && len(cards) == 0 {
		createSampleCards(store)
	}

	if sqliteCache != nil {
		if err := store.SyncCache(); err != nil {
			log.Printf("Warning: Failed to sync SQLite cache: %v", err)
		}
	}

	searchEngine := search.NewEngine(sqliteCache)
	mcpServer, err := mcp.NewMCPServer(store, searchEngine)
	if err != nil {
		log.Printf("Warning: Failed to initialize MCP server: %v", err)
	}

	server := api.NewServer(store, searchEngine, mcpServer)

	mux := http.NewServeMux()
	server.RegisterRoutes(mux)
	mux.Handle("/", ui.Handler())

	corsMiddleware := cors.Handler(cors.Options{
		AllowOriginFunc:  isAllowedOrigin,
		AllowedMethods:   []string{"GET", "POST", "PUT", "DELETE", "OPTIONS"},
		AllowedHeaders:   []string{"*"},
		ExposedHeaders:   []string{"*"},
		AllowCredentials: false,
		MaxAge:           300,
	})

	addr := fmt.Sprintf("%s:%s", *host, *port)
	cleanDir := filepath.Clean(*cardsDir)
	cleanAddr := strings.ReplaceAll(strings.ReplaceAll(addr, "\n", ""), "\r", "")
	log.Printf(
		"LocalKanban Server running on http://%s (CARDS_DIR=%s)",
		cleanAddr,
		cleanDir,
	) // #nosec G706 -- CLI startup configuration log

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	// Note: WriteTimeout is intentionally omitted (0) so long-lived MCP SSE streams are not terminated.
	// BaseContext uses ctx so open MCP SSE streams close promptly on signal instead of stalling Shutdown.
	srv := &http.Server{
		Addr:              addr,
		Handler:           corsMiddleware(mux),
		BaseContext:       func(net.Listener) context.Context { return ctx },
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		IdleTimeout:       120 * time.Second,
	}

	errCh := make(chan error, 1)
	go func() {
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
		close(errCh)
	}()

	select {
	case err := <-errCh:
		return err
	case <-ctx.Done():
		log.Println("Shutting down server...")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := srv.Shutdown(shutdownCtx); err != nil {
			log.Printf("Warning: graceful shutdown error: %v", err)
		}
		return nil
	}
}

func isAllowedOrigin(_ *http.Request, origin string) bool {
	if origin == "" {
		return true
	}
	if envOrigins := strings.TrimSpace(os.Getenv("CORS_ALLOWED_ORIGINS")); envOrigins != "" {
		if strings.HasSuffix(origin, "/") {
			return false
		}
		for allowed := range strings.SplitSeq(envOrigins, ",") {
			trimmed := strings.TrimRight(strings.TrimSpace(allowed), "/")
			if trimmed == "*" || (trimmed != "" && strings.EqualFold(trimmed, origin)) {
				return true
			}
		}
		return false
	}

	parsed, err := url.Parse(origin)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") ||
		!strings.EqualFold(origin, parsed.Scheme+"://"+parsed.Host) ||
		strings.HasSuffix(parsed.Host, ":") {
		return false
	}
	hostname := strings.ToLower(parsed.Hostname())
	return hostname == "localhost" || hostname == "127.0.0.1" || hostname == "::1"
}

func runAdd(args []string) {
	if len(args) == 0 {
		fmt.Fprintf(
			os.Stderr,
			"Error: Card title required.\nExample: localkanban add \"Fix bug\" --tags \"backend,bug\"\n",
		)
		os.Exit(1)
	}

	fs := flag.NewFlagSet("add", flag.ExitOnError)

	status := fs.String("status", "col-todo", "Status column ID")
	tagsStr := fs.String("tags", "", "Comma separated tags")
	desc := fs.String("desc", "", "Card description")
	cardsDir := fs.String(
		"cards-dir",
		getDefaultCardsDir(),
		"Directory to store card markdown files",
	)

	titleParts, flagArgs := splitAddArgs(args, fs)

	_ = fs.Parse(flagArgs)

	title := strings.Join(titleParts, " ")
	if strings.TrimSpace(title) == "" {
		fmt.Fprintf(os.Stderr, "Error: Card title cannot be empty.\n")
		os.Exit(1)
	}

	store, _, cleanup := initStoreWithCache(*cardsDir, false)
	defer cleanup()

	rank := store.NextRankForColumn(*status)

	var tags []string
	if *tagsStr != "" {
		for tag := range strings.SplitSeq(*tagsStr, ",") {
			trimmed := strings.TrimSpace(tag)
			if trimmed != "" {
				tags = append(tags, trimmed)
			}
		}
	}

	card := &model.Card{
		Title:    title,
		ColumnID: *status,
		Rank:     rank,
		Tags:     tags,
		Content:  *desc,
	}

	if err := store.SaveCard(card); err != nil {
		log.Fatalf("Failed to save card: %v", err)
	}

	fmt.Printf("Card created successfully!\n")
	fmt.Printf("ID:       %s\n", card.ID)
	fmt.Printf("Title:    %s\n", card.Title)
	fmt.Printf("Status:   %s\n", card.ColumnID)
	fmt.Printf("File:     %s\n", card.FilePath)
}

// splitAddArgs separates positional title tokens and flags so flags may appear
// either before or after the card title arguments.
func splitAddArgs(args []string, fs *flag.FlagSet) ([]string, []string) {
	type boolFlag interface {
		IsBoolFlag() bool
	}

	var titleParts, flagArgs []string
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			titleParts = append(titleParts, args[i+1:]...)
			break
		}
		if len(arg) <= 1 || !strings.HasPrefix(arg, "-") {
			titleParts = append(titleParts, arg)
			continue
		}

		flagArgs = append(flagArgs, arg)
		if strings.Contains(arg, "=") || i+1 >= len(args) {
			continue
		}
		name := strings.TrimPrefix(strings.TrimPrefix(arg, "-"), "-")
		if name == "" || strings.HasPrefix(name, "-") {
			continue
		}
		if f := fs.Lookup(name); f != nil {
			if bf, ok := f.Value.(boolFlag); !ok || !bf.IsBoolFlag() {
				i++
				flagArgs = append(flagArgs, args[i])
			}
		}
	}

	return titleParts, flagArgs
}

func runMCP(args []string) {
	fs := flag.NewFlagSet("mcp", flag.ExitOnError)

	cardsDir := fs.String(
		"cards-dir",
		getDefaultCardsDir(),
		"Directory to store card markdown files",
	)
	_ = fs.Parse(args)

	store, sqliteCache, cleanup := initStoreWithCache(*cardsDir, false)
	defer cleanup()

	if sqliteCache != nil {
		if err := store.SyncCache(); err != nil {
			log.Printf("Warning: Failed to sync SQLite cache: %v", err)
		}
	}

	searchEngine := search.NewEngine(sqliteCache)
	mcpServer, err := mcp.NewMCPServer(store, searchEngine)
	if err != nil {
		log.Fatalf("Failed to initialize MCP server: %v", err)
	}

	ctx := context.Background()
	if err := mcpServer.RunStdio(ctx); err != nil {
		log.Fatalf("MCP stdio server error: %v", err)
	}
}

func createSampleCards(store *markdown.Store) {
	samples := []*model.Card{
		{
			Title:    "LocalKanban Phase 1プロトタイプ動作確認",
			ColumnID: "col-todo",
			Rank:     lexorank.InitialRank,
			Tags:     []string{"frontend", "backend"},
			Content:  "## 実装確認リスト\n- [x] Go Webサーバー\n- [ ] React UI dnd-kit\n- [ ] Focus / Reload 同期",
		},
		{
			Title:    "dnd-kit によるカンバンカード並び替え実装",
			ColumnID: "col-in-progress",
			Rank:     lexorank.InitialRank,
			Tags:     []string{"dnd-kit", "react"},
			Content:  "LexoRankアルゴリズムと連携した並び替えドラッグ＆ドロップ",
		},
		{
			Title:    "Docker Compose 構成の定義",
			ColumnID: "col-done",
			Rank:     lexorank.InitialRank,
			Tags:     []string{"docker", "infra"},
			Content:  "Go 1.27 と Node.js 24 による開発環境のコンテナ化",
		},
	}

	for _, sample := range samples {
		_ = store.SaveCard(sample)
	}
}
