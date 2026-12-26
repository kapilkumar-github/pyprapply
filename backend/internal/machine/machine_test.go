package machine

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"pypr/backend/internal/codeprob"
	"pypr/backend/internal/db"
	"pypr/backend/internal/runner"
)

// Needs Docker with the runner image; skips without it.
func TestFakeRedisPrelude(t *testing.T) {
	d := runner.NewDocker("")
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	if err := d.Ensure(ctx); err != nil {
		t.Skip(err)
	}
	src := FakeRedisSource + `
(async () => {
  let t = 1000; const r = new FakeRedis({ now: () => t }); const assert = require('assert')
  assert.equal(await r.set('a', 1, { NX: true, PX: 100 }), 'OK'); assert.equal(await r.set('a', 2, { NX: true }), null)
  assert.equal(await r.get('a'), '1'); assert.equal(await r.pTtl('a'), 100); t += 101; assert.equal(await r.get('a'), null); assert.equal(await r.ttl('a'), -2)
  assert.equal(await r.incr('n'), 1); assert.equal(await r.incrBy('n', 4), 5); assert.equal(await r.ttl('n'), -1); assert.equal(await r.expire('n', 2), 1); assert.equal(await r.ttl('n'), 2)
  assert.equal(await r.eval((tx, keys, args) => { tx.zAdd(keys[0], 1, 'x'); tx.zAdd(keys[0], 2, 'y'); return tx.zRemRangeByScore(keys[0], 0, 1) }, { keys: ['z'] }), 1)
  assert.deepEqual(await r.zRange('z', 0, -1), ['y']); assert.equal(await r.zCard('z'), 1)
  assert.deepEqual(await r.multi().rPush('l', 'a').rPush('l', 'b').lPop('l').exec(), [1, 2, 'a'])
  await r.hSet('h', 'f', 3); assert.equal(await r.hIncrBy('h', 'f', 2), 5); assert.deepEqual(await r.hGetAll('h'), { f: '5' })
  await assert.rejects(r.incr('h'), /WRONGTYPE|not an integer/)
  r.fail(); await assert.rejects(r.get('a'), /FakeRedis: connection refused/); const calls = r.calls; r.recover(); await r.get('a'); assert.equal(r.calls, calls + 1)
  r.delay(30); const t0 = Date.now(); await r.get('a'); assert.ok(Date.now() - t0 >= 25)
  console.log('PRELUDE OK')
})().catch((e) => { console.error(e); process.exit(1) })
`
	res, err := d.Run(ctx, []runner.Job{{Language: "nodejs", Source: src}})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(res[0].Stdout, "PRELUDE OK") {
		t.Fatalf("prelude: %+v", res[0])
	}
}

const (
	stage1 = `class RateLimiter {
  constructor({ limit, windowMs, now = Date.now }) { this.limit = limit; this.windowMs = windowMs; this.now = now; this.hits = new Map() }
  allow(key) {
    const t = this.now()
    const live = (this.hits.get(key) || []).filter((x) => x > t - this.windowMs)
    const ok = live.length < this.limit
    if (ok) live.push(t)
    this.hits.set(key, live)
    return ok
  }
}
`
	stage2 = stage1 + `class RedisRateLimiter {
  constructor({ redis, limit, windowMs, now = Date.now, failOpen = true }) { Object.assign(this, { redis, limit, windowMs, now, failOpen }) }
  async allow(key) {
    const k = 'rl:' + key + ':' + Math.floor(this.now() / this.windowMs)
    const n = await this.redis.eval((tx, keys, args) => { const c = tx.incr(keys[0]); if (c === 1) tx.pExpire(keys[0], args[0]); return c }, { keys: [k], args: [this.windowMs] })
    return n <= this.limit
  }
}
`
	stage3 = stage1 + `class RedisRateLimiter {
  constructor({ redis, limit, windowMs, now = Date.now, failOpen = true }) { Object.assign(this, { redis, limit, windowMs, now, failOpen }) }
  async allow(key) {
    try {
      const k = 'rl:' + key + ':' + Math.floor(this.now() / this.windowMs)
      const n = await this.redis.eval((tx, keys, args) => { const c = tx.incr(keys[0]); if (c === 1) tx.pExpire(keys[0], args[0]); return c }, { keys: [k], args: [this.windowMs] })
      return n <= this.limit
    } catch (e) {
      return this.failOpen
    }
  }
}
`
)

func rateLimiter() (stages, solutions []byte) {
	st := []Stage{
		{N: 1, Title: "In-memory", Requirements: "R1", Hints: []string{"use a Map"}, Tests: []codeprob.Test{
			{Name: "allows up to the limit", Code: `const l = new RateLimiter({ limit: 2, windowMs: 1000 }); assert.equal(l.allow('a'), true); assert.equal(l.allow('a'), true); assert.equal(l.allow('a'), false)`},
			{Name: "window slides", Hidden: true, Code: `// HIDDEN_CODE_TOKEN
let t = 0; const l = new RateLimiter({ limit: 1, windowMs: 100, now: () => t }); assert.equal(l.allow('a'), true); t = 150; assert.equal(l.allow('a'), true)`},
		}},
		{N: 2, Title: "Shared Redis", Requirements: "R2", Hints: []string{"use eval"}, Tests: []codeprob.Test{
			{Name: "two instances share the limit", Code: `const redis = new FakeRedis(); const a = new RedisRateLimiter({ redis, limit: 2, windowMs: 1000 }); const b = new RedisRateLimiter({ redis, limit: 2, windowMs: 1000 })
assert.equal(await a.allow('u'), true); assert.equal(await b.allow('u'), true); assert.equal(await a.allow('u'), false)`},
		}},
		{N: 3, Title: "Redis down", Requirements: "R3", Hints: []string{"catch"}, Tests: []codeprob.Test{
			{Name: "fails open", Code: `const redis = new FakeRedis(); redis.fail(); const l = new RedisRateLimiter({ redis, limit: 1, windowMs: 1000 }); assert.equal(await l.allow('u'), true)`},
			{Name: "fails closed on request", Hidden: true, Code: `const redis = new FakeRedis(); redis.fail(); const l = new RedisRateLimiter({ redis, limit: 1, windowMs: 1000, failOpen: false }); assert.equal(await l.allow('u'), false)`},
		}},
	}
	a, _ := json.Marshal(st)
	b, _ := json.Marshal(map[string]string{"1": stage1 + "// SECRET_SOLUTION", "2": stage2, "3": stage3})
	return a, b
}

func jsonUnmarshal(b []byte, v any) error { return json.Unmarshal(b, v) }

// env is a migrated, disposable database: TEST_DATABASE_URL=postgres://… go test -p 1 ./internal/machine
type env struct {
	t    *testing.T
	pool *pgxpool.Pool
}

func newEnv(t *testing.T, _ runner.Runner) *env {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}
	ctx := context.Background()
	if err := db.Migrate(ctx, url); err != nil {
		t.Fatal(err)
	}
	pool, err := db.Open(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if _, err := pool.Exec(ctx, `delete from mc_problems`); err != nil {
		t.Fatal(err)
	}
	return &env{t, pool}
}
