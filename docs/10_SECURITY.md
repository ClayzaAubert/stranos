# 10. Keamanan

Stranos menjalankan kode pihak lain di server milik sendiri. Ini adalah risiko utama dan menentukan banyak keputusan desain. Dokumen ini wajib dibaca sebelum mengerjakan auth, upload, agent, atau systemd.

## 1. Aset yang dilindungi

| Aset | Dampak jika bocor/rusak |
|---|---|
| Private key GitHub App | Penyerang bertindak sebagai App di semua repo ter-install |
| `ENCRYPTION_KEY` | Env var user (secret app) terbaca |
| Sesi dashboard | Akses penuh ke project user |
| Akses root host (via agent) | Kompromi total server |
| Data app user | Kebocoran antar-project |
| Ketersediaan | Satu app boros sumber daya mengganggu semua |

## 2. Threat model (STRIDE ringkas)

| Ancaman | Contoh | Kontrol |
|---|---|---|
| **Spoofing** upload | Pihak lain mengunggah artefak ke project orang | OIDC: signature, `aud`, `repository_id`, `job_workflow_ref`, `ref` (`06` §6) |
| Spoofing webhook | Webhook palsu mengubah status | HMAC `X-Hub-Signature-256` |
| **Tampering** artefak | Arsip berisi path traversal/symlink | Ekstraksi aman + validasi, SHA-256, non-root |
| Tampering workflow | User mengubah workflow agar memanggil kode lain | Verifikasi `job_workflow_ref` menolak workflow non-resmi |
| **Repudiation** | Aksi sensitif tak tercatat | `audit_log` |
| **Info disclosure** | App A membaca data app B | User sistem terpisah, `0700`, `ProtectHome`, `ProtectProc=invisible` |
| Disclosure env | Env bocor lewat log/API | Enkripsi AES-GCM, tidak di-log, endpoint reveal dicatat |
| **DoS** | App menghabiskan CPU/RAM/disk | `MemoryMax`, `CPUQuota`, `TasksMax`, batas artefak, kuota project |
| **Elevation** | Bug API → root | Agent terpisah, API sempit, validasi ID ULID, non-root control plane |
| XSS/session theft lintas app | JS app user mencuri sesi dashboard | Dua domain terpisah, cookie `Secure/HttpOnly/SameSite`, CSP |
| CSRF | Situs lain memicu aksi | `SameSite=Lax` + token CSRF double-submit pada metode mutasi |
| SSRF | URL dari input user diakses server | Tidak ada fitur fetch URL arbitrer; panggilan keluar hanya ke GitHub dan nodejs.org |
| Supply chain workflow | Repo workflow dikompromi | Pin tag, proteksi branch/tag, review, tanda tangan commit, `WORKFLOW_ALLOWED_REFS` |

## 3. Kontrol berdasarkan lapisan

### 3.1 Identitas dan sesi
- Cookie sesi: `HttpOnly; Secure; SameSite=Lax; Path=/`, nama `stranos_session` (di produksi memakai prefiks `__Host-`, yaitu `__Host-stranos_session`, tanpa atribut Domain).
- Token sesi 32 byte acak; DB menyimpan hash. Umur 7 hari, sliding 24 jam, dapat dicabut (logout, cabut semua).
- `state` OAuth wajib dan satu kali pakai.
- **Allowlist** `ALLOWED_GITHUB_LOGINS` wajib di produksi (atau `ALLOW_PUBLIC_SIGNUP=true` secara sadar).
- Header keamanan pada dashboard (lihat Caddyfile `08` §5.1): HSTS, CSP ketat, `X-Frame-Options: DENY`, `nosniff`, `Referrer-Policy`.
- Otorisasi per objek: setiap query project/release memfilter `owner_user_id` (atau installation yang dimiliki user). Resource milik orang lain mengembalikan `404`, bukan `403`.
- Bootstrap `/setup` sebelum GitHub App ada memakai `SETUP_TOKEN` acak dari installer. Endpoint hanya aktif bila App belum terkonfigurasi, dibatasi rate limit, dan token dihapus dari memori setelah manifest berhasil. `state` manifest ditandatangani HMAC, berumur 15 menit, dan terikat pada sesi admin atau token bootstrap.

### 3.2 Upload dan artefak
- Hanya `PUT /api/v1/ci/.../artifact` dengan OIDC valid.
- Batas: `MAX_ARTIFACT_MB` (200), `MAX_EXTRACTED_MB` (1024), 100.000 file, kedalaman 64.
- Hash SHA-256 dihitung saat streaming dan dicocokkan.
- Ekstraksi dilakukan oleh user `stranos`, bukan root, ke direktori staging yang unik, memakai `O_NOFOLLOW`/`openat`; tolak absolut/`..`/device/hardlink/symlink keluar.
- Hapus bit setuid/setgid; normalisasi izin.
- Satu upload aktif per project; antrean terbatas.
- Manifest divalidasi ketat; `cmd` tidak boleh path absolut atau keluar release.

### 3.3 Agent
- Satu-satunya jalur ke hak root; API sempit (`05` §11), tanpa eksekusi shell, tanpa string mentah ke `exec`: argumen dibangun dari ID tervalidasi dan nilai enum.
- Socket `0660 root:stranos`.
- Semua tulis file atomik dan di dalam akar yang diizinkan (`APPS_ROOT`, `ENV_DIR`, `CADDY_SNIPPETS_DIR`, `/opt/stranos`).
- Template unit ditulis dari struct bertipe, bukan interpolasi string dari input user. Field bebas (cmd) divalidasi dan di-quote (`systemd.Escape`).
- Hardening unit agent (lihat `08` §7).
- Tes fuzz untuk validator ID, path, manifest, dan escape.

### 3.4 Isolasi app user
- User sistem per project (tanpa shell/home), release read-only, `shared/` satu-satunya area tulis.
- Hardening unit (`08` §3): `NoNewPrivileges`, `ProtectSystem=strict`, `PrivateTmp`, `PrivateDevices`, `ProtectProc=invisible`, `CapabilityBoundingSet=` kosong, `SystemCallFilter`, `RestrictAddressFamilies`, `RestrictNamespaces`.
- Batas sumber daya: `MemoryMax`, `CPUQuota`, `TasksMax`, `LimitNOFILE`.
- Disk: batas ukuran per project dipantau (`du` terjadwal) dan peringatan di dashboard; opsional XFS project quota.
- **MariaDB tidak boleh terjangkau app**: `skip-networking` dan socket hanya untuk user `stranos` (grup khusus). Ini penting karena app berjalan di host yang sama.
- Control plane, agent, dan MariaDB tidak menerima koneksi dari user app: `8080` hanya `127.0.0.1` dan membutuhkan autentikasi; socket agent izin grup.

### 3.5 Jaringan
- Firewall hanya membuka 22/80/443.
- Blokir akses app ke endpoint metadata cloud (`169.254.169.254`) dengan nftables per user (`meta skuid`), serta ke port control plane `8080`:

```
table inet stranos {
  chain output {
    type filter hook output priority 0; policy accept;
    meta skuid >= 60000 ip daddr 169.254.169.254 drop
    meta skuid >= 60000 ip daddr 127.0.0.1 tcp dport 8080 drop
  }
}
```
  (User app `app-*` dialokasikan dari rentang UID sistem khusus ≥ 60000.)
- **Risiko yang diketahui**: app A masih bisa menghubungi port app B di `127.0.0.1`. Dikurangi dengan autentikasi di app B; dihilangkan penuh di fase 2 lewat nftables per-UID (hanya izinkan koneksi ke port milik sendiri) atau network namespace.

### 3.6 Secret
- Rahasia platform berada di env/file `0640 root:stranos` (`/etc/stranos/`) dan tabel `settings`. Kredensial GitHub App (client secret, webhook secret, private key) disimpan terenkripsi AES-256-GCM dengan AAD per nama; `SESSION_SECRET`, `ENCRYPTION_KEY`, dan token DNS tetap di env file. Tidak ada rahasia yang ditulis ke log.
- Env user: AES-256-GCM di DB; didekripsi hanya saat menulis env file untuk agent; file `0600 root:root`.
- Tidak pernah di-log: token GitHub, header `Authorization`, OIDC token, isi env, body upload.
- Respons API tidak pernah memuat secret; `reveal` memerlukan sesi + CSRF dan dicatat.

### 3.7 Rantai pasok
- Reusable workflow di repo publik terpisah: proteksi branch, wajib review, tag mayor yang dipin; `WORKFLOW_ALLOWED_REFS` membatasi tag yang diterima.
- Workflow tidak mengambil skrip dari repo user; skrip build ada di repo workflow.
- Dependensi Go dan npm dipantau (`govulncheck`, `npm audit`, Dependabot).
- Binary rilis dengan checksum SHA-256 (dan disarankan tanda tangan); `install.sh` memverifikasinya.
- Node diunduh dari nodejs.org dengan verifikasi SHA-256.

## 4. Rate limit dan penyalahgunaan

Lihat `05` §1.4. Tambahan: batas project per user (`MAX_PROJECTS_PER_USER`), antrean build per project, pembatasan percobaan login, dan pembersihan sesi.

## 5. Audit log

Dicatat: login, logout, buat/hapus project, ubah env (key saja, bukan nilai), reveal env, promote/rollback, perubahan pengaturan, kegagalan OIDC. Simpan `user_id`, `project_id`, `action`, `ip`, `meta`.

## 6. Hardening host (checklist server)

- [ ] Login SSH hanya dengan key, nonaktifkan password dan root login
- [ ] `ufw`/nftables aktif seperti §3.5
- [ ] `unattended-upgrades` aktif
- [ ] `fail2ban` atau setara untuk SSH
- [ ] Waktu tersinkron (`systemd-timesyncd`/chrony), penting untuk `exp` OIDC dan TLS
- [ ] MariaDB: `skip-networking`, user `stranos` terbatas
- [ ] `/etc/stranos` `0750 root:stranos`, file secret `0640`
- [ ] Backup terenkripsi dan diuji restore (termasuk `ENCRYPTION_KEY`)
- [ ] Pemantauan disk, RAM, dan status service

## 7. Respons insiden

| Skenario | Langkah |
|---|---|
| Private key GitHub App bocor | Generate key baru di GitHub, ganti file, restart; cabut key lama |
| `ENCRYPTION_KEY` bocor | Rotasi (`stranos rotate-keys`), minta user mengganti secret yang sensitif |
| Sesi dicuri | Hapus baris `sessions` user terkait, paksa login ulang |
| App berbahaya | `POST /pause` atau `systemctl stop app-<id>`, hapus route, selidiki log, cabut akses user (allowlist) |
| Workflow resmi dikompromi | Cabut tag, ubah `WORKFLOW_ALLOWED_REFS` ke tag aman, rilis versi baru, audit release yang dibangun pada rentang waktu itu |

## 8. Pelaporan kerentanan

Sediakan `SECURITY.md` di repo dengan kontak dan kebijakan pengungkapan.

## 9. Checklist review keamanan (untuk setiap PR sensitif)

- [ ] Input divalidasi (panjang, charset, enum) di tepi sistem
- [ ] Tidak ada string interpolasi ke shell/SQL/unit file
- [ ] Otorisasi per objek diuji (akses lintas user mengembalikan 404)
- [ ] Tidak ada secret di log/response/error
- [ ] Batas ukuran dan waktu ada pada operasi I/O
- [ ] Tes negatif untuk kasus berbahaya ditambahkan
