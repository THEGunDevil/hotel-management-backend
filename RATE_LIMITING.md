# Shared rate limiting

Production requires these environment variables on the Go service.

| Variable | Value |
| --- | --- |
| `APP_ENV` | `production` |
| `REDIS_URL` | Redis connection URL, preferably `rediss://` with authentication |
| `RATE_LIMIT_PROXY_SECRET` | A random secret of at least 32 bytes |

Set the same `RATE_LIMIT_PROXY_SECRET` on the Vercel frontend as a **server-only** environment variable. Never use a `NEXT_PUBLIC_` prefix. Redeploy both services after setting the variables. Use a separate Redis database or instance for each environment.

The Vercel API route signs the visitor IP supplied by Vercel. The backend accepts that IP only with a valid, recent signature. Direct API requests use the connection address or Gin's explicitly configured trusted proxies. Only set `TRUSTED_PROXIES` to the actual IP ranges of your backend's trusted ingress. Never trust arbitrary forwarding headers.

Login limits are 20 attempts per IP per minute and 30 per account per 15 minutes. Other existing endpoint limits use the same Redis counters. Successful attempts also count. Redis errors return 503 for limited routes. Production startup fails if Redis or the signing secret is missing or unavailable.

PostgreSQL stores hotel records. Redis independently stores rate-limit counters. The Go backend connects to both services separately.

For local development, leave `REDIS_URL` empty to use process memory. A configured but unreachable Redis instance also falls back to memory with a warning. To test shared counters, run a local Redis instance and set `REDIS_URL=redis://localhost:6379/0`. Render private hostnames are reachable from the Render private network.

PostgreSQL accepts either `DATABASE_URL` or the individual `DB_HOST`, `DB_PORT`, `DB_USER`, `DB_PASSWORD`, `DB_NAME` and `DB_SSLMODE` settings. `DATABASE_URL` takes precedence.

The frontend signs requests only on Vercel, where the platform supplies the trusted visitor header.
