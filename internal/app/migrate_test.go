package app

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestLoadMigrations(t *testing.T) {
	migrations, err := loadMigrations()
	if err != nil {
		t.Fatalf("loadMigrations: %v", err)
	}
	if len(migrations) < 2 {
		t.Fatalf("loaded %d migrations, want at least 2", len(migrations))
	}

	for i, m := range migrations {
		if i > 0 && m.version <= migrations[i-1].version {
			t.Errorf("migrations are not ordered: %q follows %q", m.name, migrations[i-1].name)
		}
		if strings.TrimSpace(m.sql) == "" {
			t.Errorf("migration %q is empty", m.name)
		}
	}
	if migrations[0].version != 1 {
		t.Errorf("first migration version = %d, want 1", migrations[0].version)
	}
}

// databaseAt returns a fresh schema migrated up to and including version, as a
// pool for writing data into it and the URL a server can later be started on.
// Starting one applies the remaining migrations, the way a deploy would.
func databaseAt(t *testing.T, version int) (*pgxpool.Pool, string) {
	t.Helper()
	ctx := context.Background()
	url := testDatabaseURL(t)
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(pool.Close)

	all, err := loadMigrations()
	if err != nil {
		t.Fatalf("loadMigrations: %v", err)
	}
	var upTo []migration
	for _, m := range all {
		if m.version <= version {
			upTo = append(upTo, m)
		}
	}
	if _, err := applyMigrations(ctx, pool, slog.New(slog.NewTextHandler(io.Discard, nil)), upTo); err != nil {
		t.Fatalf("migrate to version %d: %v", version, err)
	}
	return pool, url
}

// serverOn starts the application on a database databaseAt prepared. The
// schema testServer makes for itself is left empty and dropped with the rest.
func serverOn(t *testing.T, url string) *harness {
	t.Helper()
	return testServer(t, func(cfg *Config) { cfg.DatabaseURL = url })
}

// seedThread writes a one-post thread straight into a version 5 schema. It is
// SQL rather than the store because the store follows the latest schema, and
// this has to keep working against the old one after the store moves on.
func seedThread(t *testing.T, pool *pgxpool.Pool, board, subject string) {
	t.Helper()
	ctx := context.Background()
	for _, step := range []struct {
		query string
		args  []any
	}{
		{`INSERT INTO threads (board_id, no, subject) SELECT id, 1, $2 FROM boards WHERE slug = $1`,
			[]any{board, subject}},
		{`INSERT INTO posts (thread_id, board_id, no, body, is_op)
		  SELECT t.id, t.board_id, 1, $2, TRUE FROM threads t JOIN boards b ON b.id = t.board_id
		  WHERE b.slug = $1 AND t.no = 1`, []any{board, "the opening post"}},
		{`UPDATE boards SET next_post_no = 2 WHERE slug = $1`, []any{board}},
	} {
		if tag, err := pool.Exec(ctx, step.query, step.args...); err != nil || tag.RowsAffected() != 1 {
			t.Fatalf("seed a thread on /%s/: %v (%d rows)", board, err, tag.RowsAffected())
		}
	}
}

func boardID(t *testing.T, pool *pgxpool.Pool, slug string) int {
	t.Helper()
	var id int
	if err := pool.QueryRow(context.Background(), `SELECT id FROM boards WHERE slug = $1`, slug).Scan(&id); err != nil {
		t.Fatalf("id of /%s/: %v", slug, err)
	}
	return id
}

// The three boards 0001 seeded are renamed in place by 0006: same row, new
// address, and every thread on them still there and still taking replies.
func TestBoardSetRenamesKeepTheirThreads(t *testing.T) {
	pool, url := databaseAt(t, 5)
	renames := map[string]string{"placements": "career", "research": "grad", "general": "meta"}
	ids := map[string]int{}
	for old := range renames {
		seedThread(t, pool, old, "posted on /"+old+"/")
		ids[old] = boardID(t, pool, old)
	}

	h := serverOn(t, url)
	for old, renamed := range renames {
		if id := boardID(t, pool, renamed); id != ids[old] {
			t.Errorf("/%s/ is row %d, want row %d, the /%s/ it was renamed from", renamed, id, ids[old], old)
		}
		var out map[string]any
		if status := h.do(http.MethodGet, "/api/boards/"+old, nil, &out); status != http.StatusNotFound {
			t.Errorf("GET /api/boards/%s: status %d, want 404 once it is renamed", old, status)
		}

		detail := fetchThread(t, h, renamed, 1)
		if detail.Subject != "posted on /"+old+"/" || detail.Board.Slug != renamed {
			t.Errorf("/%s/ thread 1 = %q on /%s/, want the thread from /%s/", renamed, detail.Subject, detail.Board.Slug, old)
		}
		// Numbering carries on from where the old board left it.
		if reply := h.reply(renamed, 1, "", "still open", false); reply.No != 2 {
			t.Errorf("first reply on /%s/ = No. %d, want 2", renamed, reply.No)
		}
	}

	var meta Board
	h.get("/api/boards/meta", &meta)
	if meta.Name != "Meta" || !strings.Contains(meta.Description, "educhan") {
		t.Errorf("/meta/ = %+v, want the new name and description", meta)
	}
}

// A database that already has a board under one of the new slugs — one a
// moderator opened before 0006 ran — keeps it as it was. The rename that would
// collide with it is skipped, and the old board stays where it was.
func TestBoardSetLeavesExistingBoardsAlone(t *testing.T) {
	pool, url := databaseAt(t, 5)
	ctx := context.Background()
	if _, err := pool.Exec(ctx, `
		INSERT INTO boards (slug, name, description, thread_limit) VALUES
		    ('meta', 'Ours', 'opened by hand', 7),
		    ('math', 'Maths', 'also by hand', 9)`); err != nil {
		t.Fatalf("insert boards: %v", err)
	}
	seedThread(t, pool, "general", "still on /general/")

	h := serverOn(t, url)
	for slug, want := range map[string]Board{
		"meta": {Slug: "meta", Name: "Ours", Description: "opened by hand", ThreadLimit: 7},
		"math": {Slug: "math", Name: "Maths", Description: "also by hand", ThreadLimit: 9},
	} {
		var got Board
		h.get("/api/boards/"+slug, &got)
		if got.Name != want.Name || got.Description != want.Description || got.ThreadLimit != want.ThreadLimit {
			t.Errorf("/%s/ = %+v, want it untouched: %+v", slug, got, want)
		}
	}
	if detail := fetchThread(t, h, "general", 1); detail.Subject != "still on /general/" {
		t.Errorf("/general/ thread 1 = %q, want it where it was", detail.Subject)
	}

	// The renames that had room still happened, and the listing puts the whole
	// set in its order whichever row holds each slug, with the leftover after.
	var out struct {
		Boards []Board `json:"boards"`
	}
	h.get("/api/boards", &out)
	var slugs []string
	for _, b := range out.Boards {
		slugs = append(slugs, b.Slug)
	}
	if want := append(slices.Clone(seededBoards), "general"); !slices.Equal(slugs, want) {
		t.Errorf("boards = %v, want %v", slugs, want)
	}
}

// 0023 gives the board set its rules and reminders, and leaves a board alone
// whose rules somebody has written already.
func TestBoardRulesLeaveWrittenOnesAlone(t *testing.T) {
	pool, url := databaseAt(t, 20)
	if _, err := pool.Exec(context.Background(), `
		UPDATE boards SET rules = 'Lab coats on.' WHERE slug = 'chem'`); err != nil {
		t.Fatalf("write rules: %v", err)
	}

	h := serverOn(t, url)
	var chem, med, math Board
	h.get("/api/boards/chem", &chem)
	h.get("/api/boards/med", &med)
	h.get("/api/boards/math", &math)
	if chem.Rules != "Lab coats on." || chem.Reminder != "" {
		t.Errorf("/chem/ has the rules %q and the reminder %q, want the rules it had and no reminder", chem.Rules, chem.Reminder)
	}
	if !strings.HasPrefix(med.Rules, "1. ") || !strings.Contains(med.Rules, "\n\n2. ") || med.Reminder == "" {
		t.Errorf("/med/ has the rules %q and the reminder %q, want two rules and a reminder", med.Rules, med.Reminder)
	}
	if math.Rules != "" || math.Reminder == "" {
		t.Errorf("/math/ has the rules %q and the reminder %q, want a reminder alone", math.Rules, math.Reminder)
	}
}

// Phase 0 reserved only the server's own routes, so a moderator could open
// /archive/ or /rules/; those words are now pages of the site, and the UI
// reads the path as the page. Starting up moves such a board to
// "<slug>-board", keeping its row and its threads, rather than leaving it in
// the board list with every link to it landing somewhere else.
func TestBoardsUnderNewlyReservedSlugsAreRenamed(t *testing.T) {
	pool, url := databaseAt(t, 4)
	ctx := context.Background()
	if _, err := pool.Exec(ctx, `
		INSERT INTO boards (slug, name) VALUES
		    ('archive', 'Archive'), ('rules', 'Rules'), ('rules-board', 'Taken'), ('u', 'U')`); err != nil {
		t.Fatalf("insert boards: %v", err)
	}
	seedThread(t, pool, "archive", "posted on /archive/")
	ids := map[string]int{"archive": boardID(t, pool, "archive"), "rules": boardID(t, pool, "rules"), "u": boardID(t, pool, "u")}

	var logs syncBuffer
	h := testServerLogging(t, func(cfg *Config) { cfg.DatabaseURL = url }, &logs)
	for old, renamed := range map[string]string{"archive": "archive-board", "rules": "rules-board-2", "u": "board-u"} {
		if id := boardID(t, pool, renamed); id != ids[old] {
			t.Errorf("/%s/ is row %d, want row %d, the /%s/ it was renamed from", renamed, id, ids[old], old)
		}
		if !strings.Contains(logs.String(), `"from":"`+old+`","to":"`+renamed+`"`) {
			t.Errorf("the rename of /%s/ to /%s/ was not logged:\n%s", old, renamed, logs.String())
		}
	}
	if detail := fetchThread(t, h, "archive-board", 1); detail.Subject != "posted on /archive/" {
		t.Errorf("/archive-board/ thread 1 = %q, want the thread from /archive/", detail.Subject)
	}
	var taken Board
	h.get("/api/boards/rules-board", &taken)
	if taken.Name != "Taken" {
		t.Errorf("/rules-board/ = %+v, want the board that already had the slug, untouched", taken)
	}
}

// A database a newer release migrated is one this binary does not fully
// understand. It still serves — a rollback has to be possible — but says so
// loudly, and the sweeper, which deletes for good, refuses to run on it.
func TestSchemaFromANewerReleaseStopsTheSweeper(t *testing.T) {
	pool, url := databaseAt(t, 1000)
	if _, err := pool.Exec(context.Background(),
		`INSERT INTO schema_migrations (version, name) VALUES (1001, '1001_from_the_future.sql')`); err != nil {
		t.Fatalf("record a future migration: %v", err)
	}

	var logs syncBuffer
	h := testServerLogging(t, func(cfg *Config) { cfg.DatabaseURL = url }, &logs)
	if !strings.Contains(logs.String(), `"unknown_versions":[1001]`) {
		t.Errorf("starting on a newer schema logged nothing about it:\n%s", logs.String())
	}
	if _, err := h.app.Sweep(context.Background()); err == nil || !strings.Contains(err.Error(), "1001") {
		t.Errorf("sweep on a newer schema = %v, want a refusal naming the version", err)
	}
	var out map[string]any
	if status := h.do(http.MethodGet, "/api/boards", nil, &out); status != http.StatusOK {
		t.Errorf("GET /api/boards on a newer schema: status %d, want the server still serving", status)
	}
}

// The migrations' lock is the session's, so a connection whose unlock failed
// still holds it, and handed back to the pool it would keep every other
// instance waiting in migrate until the pool retires it, up to an hour later
// by pgxpool's default lifetime. migrate closes it instead, and the lock goes
// with its session. Here the unlock is refused as an operator's
// pg_cancel_backend would refuse it, by a proxy that answers it in the
// database's place, which leaves the connection otherwise sound.
func TestAnUnlockThatFailsClosesItsConnection(t *testing.T) {
	ctx := context.Background()
	databaseURL := testDatabaseURL(t)
	admin, err := pgxpool.New(ctx, databaseURL)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(admin.Close)

	proxy := startRefusingProxy(t, databaseURL, "pg_advisory_unlock")
	appName := fmt.Sprintf("educhan_unlock_refused_%d", time.Now().UnixNano())
	u, err := url.Parse(databaseURL)
	if err != nil {
		t.Fatalf("parse the database URL: %v", err)
	}
	u.Host = proxy
	query := u.Query()
	query.Del("host")
	query.Set("application_name", appName)
	u.RawQuery = query.Encode()
	pool, err := pgxpool.New(ctx, u.String())
	if err != nil {
		t.Fatalf("connect through the proxy: %v", err)
	}
	t.Cleanup(pool.Close)

	var logs syncBuffer
	if _, err := migrate(ctx, pool, slog.New(slog.NewTextHandler(&logs, nil))); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	// The unlock was refused, so the lock was still the session's.
	if out := logs.String(); !strings.Contains(out, "could not release migration lock") || !strings.Contains(out, refusedUnlock) {
		t.Fatalf("the unlock was not refused; the log:\n%s", out)
	}

	held := true
	for deadline := time.Now().Add(5 * time.Second); held && time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		if err := admin.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM pg_locks l JOIN pg_stat_activity a USING (pid)
			WHERE l.locktype = 'advisory' AND a.application_name = $1)`, appName).Scan(&held); err != nil {
			t.Fatalf("look for the migrations' lock: %v", err)
		}
	}
	if held {
		t.Errorf("the pool still held the migrations' lock five seconds after migrate returned, on the connection whose unlock was refused (%d open)",
			pool.Stat().TotalConns())
	}
}

// The docs say that migrate waits two seconds at most for the migrations'
// lock to be given back, and for a migration's COMMIT after a stop.
func TestMigrateWaitsTwoSecondsForWhatItOwes(t *testing.T) {
	if migrateAnswerTimeout != 2*time.Second {
		t.Errorf("migrate waits %v for a commit or the lock's release, want the two seconds the docs quote", migrateAnswerTimeout)
	}
}

// refusedUnlock is what startRefusingProxy answers in the database's place.
const refusedUnlock = "canceling statement due to user request"

// startRefusingProxy forwards connections to the database at databaseURL,
// but for the first message a client sends that holds statement: that one
// goes no further, and the client is answered with refusedUnlock and then
// ready for the next query, as a statement cancelled by the database would
// be. It returns the proxy's address.
func startRefusingProxy(t *testing.T, databaseURL, statement string) string {
	t.Helper()
	cfg, err := pgconn.ParseConfig(databaseURL)
	if err != nil {
		t.Fatalf("parse the database URL: %v", err)
	}
	network, upstream := "tcp", net.JoinHostPort(cfg.Host, fmt.Sprint(cfg.Port))
	if strings.HasPrefix(cfg.Host, "/") {
		network, upstream = "unix", filepath.Join(cfg.Host, fmt.Sprintf(".s.PGSQL.%d", cfg.Port))
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}

	// An ErrorResponse, then a ReadyForQuery outside any transaction.
	fields := []byte("SERROR\x00VERROR\x00C57014\x00M" + refusedUnlock + "\x00\x00")
	refusal := binary.BigEndian.AppendUint32([]byte{'E'}, uint32(4+len(fields)))
	refusal = append(refusal, fields...)
	refusal = append(refusal, 'Z', 0, 0, 0, 5, 'I')

	var mu sync.Mutex
	var refused bool
	var conns []net.Conn
	t.Cleanup(func() {
		ln.Close()
		mu.Lock()
		defer mu.Unlock()
		for _, c := range conns {
			c.Close()
		}
	})
	go func() {
		for {
			client, err := ln.Accept()
			if err != nil {
				return
			}
			server, err := net.Dial(network, upstream)
			if err != nil {
				client.Close()
				continue
			}
			mu.Lock()
			conns = append(conns, client, server)
			mu.Unlock()
			go func() {
				defer server.Close()
				_, _ = io.Copy(client, server)
			}()
			go func() {
				defer client.Close()
				buf := make([]byte, 32<<10)
				for {
					n, err := client.Read(buf)
					if n > 0 {
						mu.Lock()
						refuse := !refused && bytes.Contains(buf[:n], []byte(statement))
						refused = refused || refuse
						mu.Unlock()
						if refuse {
							_, _ = client.Write(refusal)
						} else if _, err := server.Write(buf[:n]); err != nil {
							return
						}
					}
					if err != nil {
						server.Close()
						return
					}
				}
			}()
		}
	}()
	return ln.Addr().String()
}

// ANALYZE copies a sample of each column's values into pg_statistic, where
// pg_stats shows them, and autovacuum runs it by itself after enough writes:
// for the pending table, email hashes of codes in flight beside expiries to
// the microsecond, kept after the rows are gone and through every rewrite and
// vacuum of the verification tables. 0015 deletes what had been gathered
// before it, stops anything being gathered again, and turns autovacuum off on
// both tables, since the times it last ran follow the writes that set it off.
// Its delete leaves the old versions in pg_statistic's files, where no query
// sees them, so the sweep writes that catalog out anew.
func TestVerificationTablesKeepNoStatistics(t *testing.T) {
	pool, url := databaseAt(t, 14)
	ctx := context.Background()
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, query, args...); err != nil {
			t.Fatalf("exec %q: %v", query, err)
		}
	}
	// fill writes a few rows into both tables, as requests and
	// confirmations would, and analyses them.
	fill := func(from int) {
		t.Helper()
		for i := from; i < from+5; i++ {
			exec(`INSERT INTO verification_pending (email_hash, token_hash, code_hash, label, expires_at)
				VALUES (int4send($1::int), sha256(int4send($1::int)), '\x00', 'Somewhere',
				        now() + $1 * interval '1 second')`, i)
			exec(`INSERT INTO verification_credentials (email_hash, credential_id_hash, label, expires_at)
				VALUES (int4send($1::int), sha256(int4send($1::int)), 'Somewhere',
				        date_trunc('day', now()) + interval '181 days')`, i)
		}
		exec(`ANALYZE verification_pending, verification_credentials`)
	}
	sampled := func() []string {
		t.Helper()
		rows, err := pool.Query(ctx, `
			SELECT tablename || '.' || attname FROM pg_stats
			WHERE schemaname = current_schema()
			  AND tablename IN ('verification_pending', 'verification_credentials')
			ORDER BY 1`)
		if err != nil {
			t.Fatalf("read pg_stats: %v", err)
		}
		columns, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			t.Fatalf("read pg_stats: %v", err)
		}
		return columns
	}

	// Positive control: before 0015, ANALYZE keeps a sample of every column,
	// the email hashes of codes in flight among them.
	fill(0)
	if columns := sampled(); !slices.Contains(columns, "verification_pending.email_hash") {
		t.Fatalf("before 0015, pg_stats holds %v and no email hashes; the check cannot be trusted", columns)
	}

	h := serverOn(t, url)
	if columns := sampled(); len(columns) != 0 {
		t.Errorf("after 0015, pg_stats still holds statistics for %v", columns)
	}
	fill(100)
	if columns := sampled(); len(columns) != 0 {
		t.Errorf("ANALYZE after 0015 gathered statistics for %v", columns)
	}

	var autovacuumed []string
	rows, err := h.app.pool.Query(ctx, `
		SELECT relname FROM pg_class
		WHERE oid IN ('verification_pending'::regclass, 'verification_credentials'::regclass)
		  AND NOT ('autovacuum_enabled=false' = ANY (coalesce(reloptions, '{}')))`)
	if err != nil {
		t.Fatalf("read reloptions: %v", err)
	}
	if autovacuumed, err = pgx.CollectRows(rows, pgx.RowTo[string]); err != nil {
		t.Fatalf("read reloptions: %v", err)
	}
	if len(autovacuumed) != 0 {
		t.Errorf("autovacuum is still on for %v", autovacuumed)
	}

	// The samples are out of pg_stats, but 0015 only deleted them: the old
	// versions, the email hashes' histogram in pg_statistic's TOAST table and
	// the expiries' in the catalog itself, stay in those files until VACUUM
	// FULL writes the catalog out anew, and a VACUUM FULL drops them only if
	// its cutoff has passed the transaction that applied 0015.
	statistics := func() (heap, toast int64, clean bool) {
		t.Helper()
		if err := h.app.pool.QueryRow(ctx, `
			SELECT pg_relation_filenode(c.oid)::bigint, pg_relation_filenode(c.reltoastrelid)::bigint,
			       age(c.relfrozenxid) < (SELECT age(m.xmin) FROM schema_migrations m WHERE m.version = 15)
			FROM pg_class c WHERE c.oid = 'pg_catalog.pg_statistic'::regclass`).Scan(&heap, &toast, &clean); err != nil {
			t.Fatalf("read pg_statistic's files: %v", err)
		}
		return heap, toast, clean
	}
	heap, toast, _ := statistics()
	if _, err := h.app.Sweep(ctx); err != nil {
		t.Fatalf("sweep: %v", err)
	}
	swept, sweptToast, clean := statistics()
	if swept == heap || sweptToast == toast {
		t.Errorf("pg_statistic is in files %d and %d after the sweep, as before it: the samples 0015 deleted "+
			"are still in them", swept, sweptToast)
	}
	if !clean {
		t.Error("the sweep wrote pg_statistic out with a cutoff no newer than 0015, keeping what 0015 deleted")
	}
}
