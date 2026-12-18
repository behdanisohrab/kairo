# Changelog

All notable changes to Kairo are documented in this file.

## [0.4.0] - 2026-12-18

### Added

- Versioned database migrations with `schema_migrations` tracking and safe
  upgrades for existing `kairo.db` files.
- IPv6 support through the optional `vps_ipv6` setting: restricted `AAAA`
  queries are answered with the VPS IPv6 address when configured and silenced
  otherwise. Synthetic replies preserve EDNS0 and `HTTPS`/`SVCB` records are
  suppressed for split domains.
- Anti-DPI TLS ClientHello fragmentation on the SNI proxy (`sni.enable_fragmentation`,
  `sni.fragment_size`, `sni.fragment_delay_ms`).
- Concurrent upstream DNS racing (`dns.fastest_racing`), RFC 8767 serve-stale
  caching (`dns.serve_stale`), RFC 8482 `ANY` refusal and an in-memory DNS cache
  that can be flushed at runtime.
- SSRF-safe upstream resolution: private, loopback, link-local, CGNAT,
  multicast and metadata addresses are never dialed by the SNI/HTTP proxy.
- Per-user byte-level traffic accounting (`bytes_sent`, `bytes_received`) and
  bandwidth metrics in traffic analytics.
- Per-user data quota (`data_limit`, in bytes; `0` = unlimited), enforced at the
  SNI tunnel. Quota usage and remaining values are exposed via
  `GET /api/me/usage` and `GET /api/users/:id/usage`.
- Inclusive date-range filtering for user usage via
  `GET /api/users?from=YYYY-MM-DD&to=YYYY-MM-DD`.
- Full user editing (`PATCH`/`PUT /api/users/:id`) for username and password,
  plus `POST`/`PATCH /api/users/:id/data-limit`.
- CIDR ranges in the allowlist with overlap detection, admin-only CIDR
  creation, conflict codes and per-user IP/CIDR management APIs
  (`GET`/`POST`/`DELETE /api/admin/ips`, `GET/POST/DELETE /api/me/ips`).
- Custom DNS forwarding rules (`dns_forwards` config and
  `GET`/`POST`/`DELETE /api/dns-forwards`), manageable from the panel.
- Batch domain management (`POST`/`DELETE /api/restricted/batch` and
  `/api/direct/batch`).
- Runtime settings API (`GET`/`POST /api/settings`, `POST /api/settings/flush-cache`)
  with persistence back to the YAML config file.
- Encrypted Kairo backups in the `.kbk` format (`KAIROBK1`): gzip-compressed
  JSON encrypted with AES-256-GCM using an Argon2id-derived key. Includes
  database tables, domain lists and config; sessions are excluded. Available via
  `POST /api/backup/create`, `/api/backup/preview`, `/api/backup/restore`,
  `kairo backup` and `kairo restore` (passphrase via flag or
  `KAIRO_BACKUP_PASSWORD`).
- Client IP detection from reverse-proxy headers (`X-Forwarded-IP`,
  `X-Forward-IP`, `X-Real-IP`, `X-Forwarded-For`, `X-Client-IP`) when connected
  from loopback or private networks.
- HTTP forwarding for restricted domains on port 80 for allowlisted clients.
- New web panel pages: IPs & CIDR, Settings, Backup & Restore.
- Shared UI primitives (`PageHeader`, `StatCard`, `Section`, `DataTable`) and a
  collapsible sidebar shell.
- Bilingual (English/Persian) translations for all new panel screens and
  locale-aware date, byte, number and uptime formatting.

### Changed

- Redesigned the panel with a consistent page header, flat sections, single
  table-first data layouts with mobile list fallbacks, unified border-radius
  tokens and standardized empty/loading states.
- Users page now supports date-range usage filtering, data limits, inline
  metrics and a unified edit modal for credentials and limits.
- Domains page now has tabs for tunnelled, direct, user requests and DNS
  forwards, grouped/flat views and batch operations.
- Traffic and Overview pages now include bandwidth totals, upload/download
  breakdowns, top IPs and richer stat cards.
- Settings page controls TLS fragmentation, DNS reliability and cache flushing.
- Backup page provides side-by-side create and restore panels with preview and
  confirmation steps.
- Config migration (`kairo migrate`) now also applies pending database
  migrations and reports schema status.

### Fixed

- CORS origin matching now compares exact hosts and ports instead of substring
  matching.
- DoT listener now handles multiple queries per connection with RFC 7858
  framing, idle/read timeouts and proper length-prefixed writes.
- Upstream DNS queries use a 2-second timeout with TCP fallback on truncation.
- Loopback/self connections are excluded from traffic logs and analytics.
- SNI proxy half-close handling and download draining fixed; CNAME chains up to
  5 hops are followed during upstream resolution.
- HTTP/2 compatibility and tunnel keep-alive behavior improved.
- User login timestamps are stored in a consistent scannable SQLite format.
- Admin IP mutations resolve to a real user row and are reflected immediately
  in the in-memory allowlist cache.
- Deleting a user atomically removes sessions, domain requests and allowlist
  entries.
- `data_limit` is validated before user creation.

### Security

- CIDR ranges can only be added by admins; regular users remain restricted to
  single IP addresses.
- IP and CIDR overlap detection prevents duplicate or shadowed allowlist
  entries and reports explicit conflict codes.
- Backup restore keeps the current session alive, re-ensures an admin account
  and restricts config restores to the `sni` and `dns` sections.
- SNI/HTTP upstream dialing blocks private, loopback, link-local, CGNAT,
  metadata and non-routable targets.
