# 09. DNS dan Domain

Stranos memakai **dua domain terpisah**.

| Variabel | Contoh | Fungsi |
|---|---|---|
| `DASHBOARD_DOMAIN` | `dash.contohmu.com` | Dashboard, API, webhook GitHub, upload build |
| `APPS_DOMAIN` | `contohapp.dev` | Subdomain otomatis tiap project: `<slug>.contohapp.dev` |

## 1. Kenapa dipisah

Kode user berjalan di `APPS_DOMAIN`. Jika satu domain induk dengan dashboard, JavaScript app user dapat memengaruhi cookie atau sesi dashboard (cookie yang di-set untuk `.contohmu.com`, serangan subdomain takeover, atau XSS lintas subdomain). Dengan domain berbeda, origin dan cookie terpisah total, seperti `vercel.com` vs `vercel.app`. `APPS_DOMAIN` sebaiknya domain murah yang tidak dipakai untuk hal lain, dan **tidak boleh** berada di bawah `DASHBOARD_DOMAIN`.

Validasi konfigurasi saat start: `APPS_DOMAIN` tidak boleh sama dengan atau menjadi subdomain/induk dari `DASHBOARD_DOMAIN`; bila ya, Stranos menolak start.

Jika platform dibuka untuk publik, daftarkan `APPS_DOMAIN` ke **Public Suffix List** agar browser memperlakukan tiap subdomain sebagai situs terpisah.

## 2. Ringkasan record

Ganti `SERVER_IP` (IPv4) dan `SERVER_IPV6` (opsional).

**Zona `contohmu.com` (dashboard)**

| Type | Name | Value | TTL |
|---|---|---|---|
| A | `dash` | `SERVER_IP` | 300 |
| AAAA | `dash` | `SERVER_IPV6` | 300 |

**Zona `contohapp.dev` (apps)**

| Type | Name | Value | TTL |
|---|---|---|---|
| A | `*` | `SERVER_IP` | 300 |
| AAAA | `*` | `SERVER_IPV6` | 300 |
| A | `@` | `SERVER_IP` (opsional, halaman info) | 300 |
| CAA | `@` | `0 issue "letsencrypt.org"` (disarankan) | 3600 |

Satu record wildcard cukup; subdomain project baru langsung ter-resolve tanpa mengubah DNS lagi.

## 3. HTTPS: on-demand (default) atau wildcard DNS

Satu record wildcard `*` sudah cukup untuk kedua mode. Bedanya cara Caddy mendapatkan sertifikat.

### Mode default: on-demand TLS
Caddy meminta sertifikat **per subdomain** saat handshake pertama. Tidak perlu token DNS atau plugin khusus. Caddy bertanya ke Stranos lewat `GET /internal/tls/ask?domain=blog.contohapp.dev` (hanya loopback); Stranos menjawab `200` bila slug project ada atau domain custom terverifikasi.

Kelebihan: setup paling sederhana, satu record DNS, tanpa kredensial pihak ketiga. Kekurangan: akses pertama ke subdomain baru lebih lambat beberapa detik, dan Let's Encrypt membatasi sekitar 50 sertifikat per domain terdaftar per minggu. Untuk jumlah project normal di server sendiri, batas ini tidak terasa.

Aktifkan dengan `TLS_MODE=on_demand` (default installer).

### Opsional: wildcard certificate (DNS-01)
Sertifikat `*.contohapp.dev` hanya bisa lewat **DNS-01** dan membutuhkan API DNS. Pilih ini bila punya banyak project atau ingin akses pertama instan.

1. Pindahkan nameserver `contohapp.dev` ke Cloudflare (atau provider yang didukung).
2. *My Profile → API Tokens → Create Token → Edit zone DNS*, batasi ke zone `contohapp.dev` saja.
3. Jalankan installer dengan `--tls-mode dns --dns-api-token ...` atau isi `/etc/stranos/stranos.env`:
   `TLS_MODE=dns`, `DNS_PROVIDER=cloudflare`, `DNS_API_TOKEN=...`
4. Caddy dibangun dengan plugin: `xcaddy build --with github.com/caddy-dns/cloudflare` (dikerjakan `install.sh`).
5. Mode proxy awan oranye boleh dipakai setelah sertifikat terbit; set SSL mode **Full (strict)**. Pada awal setup, gunakan **DNS only**.

Provider lain: ganti plugin dengan `github.com/caddy-dns/<provider>` (route53, digitalocean, hetzner, namecheap, dll) dan `DNS_PROVIDER` yang sesuai.

Installer merender `/etc/caddy/stranos-apps-tls.caddy` sesuai mode; `Caddyfile` meng-import file itu di blok `*.{$APPS_DOMAIN}`.

## 4. Firewall

| Port | Arah | Catatan |
|---|---|---|
| 22/tcp | Masuk | SSH (batasi sumber bila bisa) |
| 80/tcp, 443/tcp, 443/udp | Masuk | HTTP/HTTPS/HTTP3 |
| 8080 | Lokal saja | Control plane, hanya `127.0.0.1` (atau `LISTEN_ADDR` pilihan installer) |
| 20000-29999 | Lokal saja | Port app, hanya `127.0.0.1` |

```
ufw default deny incoming && ufw default allow outgoing
ufw allow 22/tcp && ufw allow 80/tcp && ufw allow 443/tcp && ufw allow 443/udp && ufw enable
```

## 5. Aturan slug

| Aturan | Nilai |
|---|---|
| Regex | `^[a-z0-9]([a-z0-9-]{0,38}[a-z0-9])?$` (1-40 karakter, huruf kecil, angka, tanda hubung, tidak diawali/diakhiri `-`) |
| Tanpa `--` berurutan | Dicadangkan untuk fitur preview mendatang |
| Unik | `UNIQUE(projects.slug)`, dicek juga terhadap reserved |
| Default | Nama repo dinormalisasi (huruf kecil, selain `a-z0-9` jadi `-`, rapikan) |
| Bentrok | Tambah sufiks acak 4 karakter (`blog-x4k2`) |
| Tidak dapat diubah | Di MVP (mengubah slug mengubah URL dan route) |

**Reserved**: `www api app apps dash dashboard admin root mail smtp imap pop ns ns1 ns2 ftp status docs blog-admin cdn static assets git stranos console login auth oauth webhook webhooks internal test localhost`. Daftar ini ada di konfigurasi dan dapat ditambah.

## 6. URL

- Production: `https://<slug>.<APPS_DOMAIN>`.
- Preview per release (URL permanen per commit): tidak di MVP, karena hanya satu release berjalan per project. Lihat ADR-009 dan roadmap fase 2.

## 7. Domain custom (fase 2)

Rencana alur: user menambah `docs.contohnya.com`, Stranos menampilkan instruksi `CNAME` ke `cname.<APPS_DOMAIN>` dan TXT verifikasi `_stranos.docs` berisi token. Setelah terverifikasi, route ditambahkan dan Caddy memakai on-demand TLS (endpoint `ask` hanya mengizinkan domain terverifikasi). Tabel `domains` sudah menyiapkan `kind='custom'` dan `verified_at`.

## 8. Verifikasi dan pemeriksaan otomatis

```
dig +short dash.contohmu.com            # = SERVER_IP
dig +short apa-saja.contohapp.dev       # = SERVER_IP
curl -I https://dash.contohmu.com       # 200, sertifikat valid
curl -I https://test.contohapp.dev      # 404 dari Caddy, sertifikat valid (on-demand atau wildcard)
```

`install.sh` dan halaman admin `/setup` menjalankan pemeriksaan yang sama: resolusi A/AAAA untuk kedua domain, kecocokan dengan `PUBLIC_IP`, token DNS valid (uji membuat dan menghapus TXT `_acme-challenge` percobaan), port 80/443 terjangkau dari luar, dan menampilkan langkah yang masih kurang.

## 9. Pemecahan masalah

| Gejala | Penyebab umum | Solusi |
|---|---|---|
| Sertifikat wildcard gagal | Token DNS salah/izin kurang | Cek token (Edit DNS zona yang benar), `journalctl -u caddy` |
| On-demand menolak sertifikat | `ask` mengembalikan non-2xx | Pastikan project sudah dibuat dan `LISTEN_ADDR` benar |
| Akses pertama subdomain lambat | Penerbitan on-demand saat handshake pertama | Normal; kunjungan berikutnya memakai cache |
| Subdomain tidak ter-resolve | Record `*` belum ada/propagasi | Tunggu TTL, cek `dig` |
| ERR_SSL di Cloudflare | Mode SSL bukan Full (strict) | Ubah mode atau matikan proxy sementara |
| 404 setelah deploy | Snippet route tidak ada/Caddy belum reload | Cek `/etc/caddy/apps.d/<id>.caddy`, `caddy validate`, `systemctl reload caddy` |
| Webhook GitHub gagal | Dashboard tidak terjangkau/secret salah | Lihat "Recent deliveries" di pengaturan GitHub App |
| `APPS_DOMAIN` ditolak saat start | Berada di bawah `DASHBOARD_DOMAIN` | Pakai domain terpisah |
