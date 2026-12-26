package interview

// Questions an interview can ask (PRD section 4.2). The HLD prompts come from the practice boards (web/components/design/prompts.ts). Their hidden
// parts (what a good answer covers, the numbers, the needed components) stay on the server: nothing here reaches the browser except the title and the statement.

var hldQuestions = []Question{
	{Ref: "url-shortener", Title: "URL shortener", Statement: "Short links that redirect, with click counts. Requirements to start from: Create a short link for a long URL; Redirect a short link to the long URL; Optional custom alias and expiry; Click analytics.",
		Hidden: "Non-functional goals a good answer states: Redirects under 100 ms at p99; 99.99% availability for reads; Links are not guessable in order. Numbers a good answer works out: 100M new links per month; 100:1 read to write ratio, about 4K redirects/s on average; 5 years of links, about 6B rows. What a good design covers: Short code generation (hash, counter or random) and collisions; Read-heavy path: cache in front of the database; 301 vs 302 redirect and analytics impact; Clear API (endpoints, request and response); Data model and storage choice; Scaling plan (load balancing, partitioning, caching); Failure handling and single points of failure; Trade-offs and what you would do next.",
		Needs: []Need{
			{"Cache", []string{"cache", "redis", "memcache", "cdn"}},
			{"ID or code generation", []string{"counter", "hash", "id gen", "key gen", "snowflake", "zookeeper", "random", "base62"}},
		}},
	{Ref: "rate-limiter", Title: "Distributed rate limiter", Statement: "Limit requests per user or key across many API servers. Requirements to start from: Limit by user, IP or API key; Different limits per route or plan; Return 429 with retry information.",
		Hidden: "Non-functional goals a good answer states: Adds under 5 ms to a request; Accurate enough across servers; Fails open or closed by choice. Numbers a good answer works out: 1M requests/s across the fleet; 10M active keys. What a good design covers: Algorithm (token bucket, sliding window) and why; Shared state in Redis with atomic updates; Race conditions across servers; What happens when Redis is down; Clear API (endpoints, request and response); Data model and storage choice; Scaling plan (load balancing, partitioning, caching); Failure handling and single points of failure; Trade-offs and what you would do next.",
		Needs: []Need{
			{"Shared counter store", []string{"redis", "memcache", "shared", "counter", "store"}},
			{"Rate limiter component", []string{"limiter", "throttl", "token bucket", "sliding"}},
		}},
	{Ref: "news-feed", Title: "News feed", Statement: "A home timeline of posts from people you follow. Requirements to start from: Publish a post; See a ranked feed of followed accounts; Like and comment.",
		Hidden: "Non-functional goals a good answer states: Feed loads under 300 ms; Eventually consistent is fine; Celebrity accounts must not melt the system. Numbers a good answer works out: 300M daily users; Average 200 follows; Some accounts have 50M followers. What a good design covers: Fan-out on write vs on read, and a hybrid for celebrities; Feed cache per user; Ranking and pagination; Clear API (endpoints, request and response); Data model and storage choice; Scaling plan (load balancing, partitioning, caching); Failure handling and single points of failure; Trade-offs and what you would do next.",
		Needs: []Need{
			{"Feed cache", []string{"cache", "redis", "timeline", "feed store"}},
			{"Fan-out", []string{"fan", "queue", "kafka", "worker", "publisher", "sqs"}},
			{"Post storage", []string{"post", "tweet", "content", "db", "database"}},
		}},
	{Ref: "chat", Title: "Chat application", Statement: "One-to-one and group messaging with delivery status. Requirements to start from: Send and receive messages in real time; Group chats; Online presence and read receipts; Message history.",
		Hidden: "Non-functional goals a good answer states: Messages arrive in order per chat; No lost messages; Works on flaky mobile networks. Numbers a good answer works out: 50M daily users; 40 messages per user per day; Groups up to 500 members. What a good design covers: Connection layer (WebSocket) and routing a message to the right server; Ordering and idempotent delivery; Offline users and push notifications; Message storage and retention; Clear API (endpoints, request and response); Data model and storage choice; Scaling plan (load balancing, partitioning, caching); Failure handling and single points of failure; Trade-offs and what you would do next.",
		Needs: []Need{
			{"Real-time connection layer", []string{"websocket", "socket", "gateway", "connection", "long poll", "mqtt"}},
			{"Message queue or broker", []string{"queue", "kafka", "broker", "pub", "sub", "redis"}},
			{"Message storage", []string{"message", "cassandra", "db", "database", "store"}},
		}},
	{Ref: "ride-sharing", Title: "Ride sharing", Statement: "Match riders with nearby drivers and track trips. Requirements to start from: Request a ride; Match with a nearby driver; Live location during the trip; Pricing and payment.",
		Hidden: "Non-functional goals a good answer states: Match within seconds; Location updates every 4 seconds; A driver is never double-booked. Numbers a good answer works out: 5M drivers, 1M concurrent; Location writes: about 250K/s. What a good design covers: Geo index for nearby search (geohash, quadtree); Matching and double-booking prevention; Location ingestion pipeline; Trip state machine; Clear API (endpoints, request and response); Data model and storage choice; Scaling plan (load balancing, partitioning, caching); Failure handling and single points of failure; Trade-offs and what you would do next.",
		Needs: []Need{
			{"Location service", []string{"location", "geo", "gps", "map"}},
			{"Matching service", []string{"match", "dispatch", "assign"}},
			{"Trip storage", []string{"trip", "ride", "db", "database"}},
		}},
	{Ref: "video-streaming", Title: "Video streaming", Statement: "Upload, process and stream videos worldwide. Requirements to start from: Upload a video; Transcode into multiple resolutions; Stream with adaptive bitrate; Search and recommendations.",
		Hidden: "Non-functional goals a good answer states: Playback starts under 2 seconds; Handle huge files reliably; Cost-efficient storage. Numbers a good answer works out: 1B hours watched per day; 500 hours of video uploaded per minute. What a good design covers: Upload path (chunked, resumable) and object storage; Transcoding pipeline with a queue; CDN and caching of segments; Metadata store; Clear API (endpoints, request and response); Data model and storage choice; Scaling plan (load balancing, partitioning, caching); Failure handling and single points of failure; Trade-offs and what you would do next.",
		Needs: []Need{
			{"CDN", []string{"cdn", "edge"}},
			{"Object storage", []string{"s3", "blob", "object", "storage", "gcs"}},
			{"Transcoding", []string{"transcod", "encode", "encoder", "worker", "queue"}},
		}},
	{Ref: "notification-system", Title: "Notification system", Statement: "Send push, SMS and email notifications reliably. Requirements to start from: Send via push, SMS and email; User preferences and quiet hours; Templates; Delivery tracking.",
		Hidden: "Non-functional goals a good answer states: At-least-once delivery without duplicates for users; Spikes of millions at once; Providers fail and rate limit. Numbers a good answer works out: 10M notifications per hour at peak. What a good design covers: Queue per channel and workers; Retries with backoff and a dead-letter queue; Deduplication and idempotency; Provider failover; Clear API (endpoints, request and response); Data model and storage choice; Scaling plan (load balancing, partitioning, caching); Failure handling and single points of failure; Trade-offs and what you would do next.",
		Needs: []Need{
			{"Queue", []string{"queue", "kafka", "sqs", "rabbit", "broker"}},
			{"Delivery workers or providers", []string{"worker", "provider", "apns", "fcm", "email", "sms", "sender"}},
			{"Preferences or templates", []string{"preference", "template", "settings"}},
		}},
	{Ref: "search-autocomplete", Title: "Search autocomplete", Statement: "Suggest completions as the user types. Requirements to start from: Top suggestions for a prefix; Ranking by popularity and freshness; Personalisation (optional).",
		Hidden: "Non-functional goals a good answer states: Response under 50 ms; Suggestions update within hours. Numbers a good answer works out: 5B searches per day; Peak 100K queries/s. What a good design covers: Trie or prefix index and top-K per node; Offline aggregation of query logs; Caching at the edge and the client; Clear API (endpoints, request and response); Data model and storage choice; Scaling plan (load balancing, partitioning, caching); Failure handling and single points of failure; Trade-offs and what you would do next.",
		Needs: []Need{
			{"Index or trie", []string{"trie", "index", "elasticsearch", "lucene", "suggest"}},
			{"Cache", []string{"cache", "redis", "cdn"}},
			{"Data pipeline for popular queries", []string{"aggregat", "log", "pipeline", "kafka", "batch", "analytics"}},
		}},
	{Ref: "file-storage", Title: "File storage and sync", Statement: "Store files and sync them across devices. Requirements to start from: Upload and download files; Sync across devices; Sharing with permissions; Version history.",
		Hidden: "Non-functional goals a good answer states: Durability above everything; Resumable large uploads; Conflicts are handled. Numbers a good answer works out: 500M users; Average 10 GB each. What a good design covers: Chunking and deduplication; Metadata service vs block storage; Sync protocol and conflict resolution; Sharing and access control; Clear API (endpoints, request and response); Data model and storage choice; Scaling plan (load balancing, partitioning, caching); Failure handling and single points of failure; Trade-offs and what you would do next.",
		Needs: []Need{
			{"Object storage", []string{"s3", "blob", "object", "storage", "chunk"}},
			{"Metadata store", []string{"metadata", "db", "database", "sql"}},
			{"Sync or notification", []string{"sync", "notif", "queue", "websocket", "event"}},
		}},
	{Ref: "payments", Title: "Payment system", Statement: "Charge customers safely and keep the books right. Requirements to start from: Create a payment; Refunds; Webhooks to merchants; Reconciliation.",
		Hidden: "Non-functional goals a good answer states: Never charge twice; Strong consistency for money; Auditable. Numbers a good answer works out: 1K payments/s at peak. What a good design covers: Idempotency keys; Payment state machine and ledger; Calling external processors, timeouts and retries; Reconciliation jobs; Clear API (endpoints, request and response); Data model and storage choice; Scaling plan (load balancing, partitioning, caching); Failure handling and single points of failure; Trade-offs and what you would do next.",
		Needs: []Need{
			{"Idempotency", []string{"idempot", "dedup", "key"}},
			{"Ledger or database", []string{"ledger", "db", "database", "sql", "postgres"}},
			{"Payment provider", []string{"psp", "stripe", "provider", "gateway", "bank", "processor"}},
		}},
	{Ref: "web-crawler", Title: "Web crawler", Statement: "Crawl the web politely and store pages for indexing. Requirements to start from: Fetch pages from seed URLs; Extract links; Avoid duplicates; Respect robots.txt.",
		Hidden: "Non-functional goals a good answer states: Politeness per host; Handle traps and slow servers; Re-crawl by freshness. Numbers a good answer works out: 1B pages per month. What a good design covers: URL frontier with priority and per-host queues; Duplicate detection (URL and content); Distributed workers and DNS caching; Storage of fetched content; Clear API (endpoints, request and response); Data model and storage choice; Scaling plan (load balancing, partitioning, caching); Failure handling and single points of failure; Trade-offs and what you would do next.",
		Needs: []Need{
			{"URL frontier or queue", []string{"frontier", "queue", "kafka", "sqs", "scheduler"}},
			{"Fetchers", []string{"fetch", "crawler", "worker", "downloader"}},
			{"Storage", []string{"store", "storage", "s3", "db", "database", "blob", "index"}},
			{"Deduplication", []string{"dedup", "bloom", "seen", "hash", "fingerprint"}},
		}},
	{Ref: "distributed-cache", Title: "Distributed cache", Statement: "A key-value cache spread over many nodes. Requirements to start from: Get, set and delete with TTL; Eviction when full; Add and remove nodes.",
		Hidden: "Non-functional goals a good answer states: Sub-millisecond reads; Survive node loss; Even load across nodes. Numbers a good answer works out: 1M ops/s; 10 TB of hot data. What a good design covers: Partitioning with consistent hashing; Replication and failover; Eviction policy (LRU) and TTL; Hot keys and cache stampede; Clear API (endpoints, request and response); Data model and storage choice; Scaling plan (load balancing, partitioning, caching); Failure handling and single points of failure; Trade-offs and what you would do next.",
		Needs: []Need{
			{"Partitioning or hashing", []string{"consistent", "hash", "shard", "partition", "ring"}},
			{"Replication", []string{"replica", "replicat", "follower", "standby"}},
			{"Cache nodes", []string{"cache", "node", "redis", "memcache", "server"}},
		}},
}
