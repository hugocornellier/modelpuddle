# Production server

**Droplet:** `modelpuddle-prod-1` (DigitalOcean, NYC1), Basic Premium Intel, 1 vCPU / 2 GB RAM /
70 GB NVMe, $16/mo. Ubuntu 24.04.4 LTS, x86_64.
**Public IPv4:** 146.190.218.146 · **IPv6:** 2604:a880:400:d1:0:5:615:2001 · **Private:** 10.116.0.2
**Domain:** `modelpuddle.com` (DNS at Cloudflare, nameservers cody/meadow.ns.cloudflare.com)

## Access

```
ssh deploy@146.190.218.146
```

- `deploy` has the owner's `id_ed25519` key and passwordless sudo.
- **Root login and password login are disabled.** Fallback if SSH ever breaks: the
  DigitalOcean Web Console.

## Provisioned 2026-09-22

| Step | State |
|---|---|
| System | Fully upgraded (153 packages), rebooted onto kernel 6.8.0-139 |
| Swap | 2 GB `/swapfile`, `vm.swappiness=10` |
| SSH | `/etc/ssh/sshd_config.d/00-hardening.conf`: no root, no passwords, keys only, MaxAuthTries 3 |
| Firewall (ufw) | Deny incoming except 22, 80, 443 (v4 + v6) |
| Security updates | `unattended-upgrades` enabled (Ubuntu default) |
| Caddy | 2.11.4 from the official repo. `/etc/caddy/Caddyfile` serves static files from `/var/www/modelpuddle` (placeholder page with the logo; source in the repo at `site/placeholder/`, deploy with `scp site/placeholder/* deploy@146.190.218.146:/var/www/modelpuddle/`). To become `reverse_proxy localhost:8080` when the Go server exists; `www` 301-redirects to the apex; HTTP 308-redirects to HTTPS. Original config kept as `Caddyfile.default` |
| HTTPS | Let's Encrypt certificates for both names, obtained 2026-09-22 (first expiry 2026-12-21); Caddy renews automatically. No ACME email set |
| Docker | 29.8.1 from the official repo; json-file logs capped at 3 x 10 MB |

## Secrets (locations only, never contents)

| Secret | Location | Permissions |
|---|---|---|
| Google OAuth client (Web application `modelpuddle-web`, project `modelpuddle`) | `/etc/modelpuddle/google-oauth.json` | `root:modelpuddle 640`, dir `750`. Readable only by root and the app's service user; not by `deploy` without sudo |

- **Local copy (owner's Mac, for testing Google sign-in at localhost:8080):**
  `~/.config/modelpuddle/google-oauth.json`, mode `600`, dir `700`. Outside the repo.
- **Service user:** `modelpuddle` (system account, no login, no home). The app will run as this user.
- **Registered redirect URIs:** `https://modelpuddle.com/auth/google/callback` and
  `http://localhost:8080/auth/google/callback`.
- **Consent screen:** External, **Testing** mode (only listed test users can sign in), scopes
  `openid`, `userinfo.email`, `userinfo.profile`. Switch to Production before outside players.
- To rotate: create a new client secret in Google Cloud, pipe the new JSON over SSH exactly as
  on 2026-09-22 (`ssh ... 'umask 077; sudo sh -c "cat > /etc/modelpuddle/google-oauth.json"' < file`),
  restart the app, then delete the old secret in Google Cloud.

## Gotchas (read before changing things)

- **sshd uses the FIRST value it reads.** Drop-ins load in name order, which is why the
  hardening file is `00-`. A later file (e.g. cloud-init's `50-`) cannot override it; an
  earlier one could. Verify with `sudo sshd -T`, not by reading files.
- **Docker bypasses ufw for published ports.** Never run containers with `-p`/`--publish`.
  The grader runs with `--network none`; Caddy runs on the host and is the only thing
  exposed.
- **Resizing:** choose "CPU and RAM only" so the disk stays shrinkable-back.
- **Cloudflare proxy is OFF (grey cloud) on purpose.** Before switching it on: set Cloudflare
  SSL/TLS mode to **Full (strict)** *first*. The default "Flexible" mode talks HTTP to this
  server, Caddy redirects to HTTPS, and the site loops forever. Then configure Caddy's
  `trusted_proxies` for Cloudflare's ranges so logs show real visitor IPs, and restrict the
  firewall's 80/443 to Cloudflare's IP ranges (otherwise attackers can bypass the proxy by
  hitting the IP directly).

## Still to do

- [ ] Pre-launch: Run `admin demo-purge --yes`.
- [ ] Automated backups (DigitalOcean panel)
- [ ] Reserved IP (optional; if assigned, point DNS at it instead of the droplet IP)
- [ ] DigitalOcean Cloud Firewall: inbound 22/80/443
- [x] Cloudflare `A` record `@` -> 146.190.218.146 + `CNAME` `www`, DNS only (2026-09-22)
- [x] Caddy serving `https://modelpuddle.com` with automatic HTTPS (2026-09-22)
- [ ] Cloudflare proxy on, before outside players arrive (see gotcha above)
