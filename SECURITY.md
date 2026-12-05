# Kebijakan Keamanan

Stranos menjalankan kode pihak lain di server, jadi laporan keamanan sangat kami hargai.

## Melaporkan kerentanan

**Jangan membuka issue publik** untuk masalah keamanan.

Gunakan **Private vulnerability reporting** GitHub:
https://github.com/ClayzaAubert/stranos/security/advisories/new

Sertakan: deskripsi, langkah reproduksi, versi/commit, dampak, dan saran perbaikan bila ada.

## Yang kami upayakan

- Konfirmasi laporan dalam 3 hari kerja.
- Kabar perkembangan minimal tiap 7 hari.
- Perbaikan dan advisory publik setelah patch tersedia; pelapor dicantumkan bila berkenan.

## Cakupan prioritas

- Bypass verifikasi OIDC atau upload ke project orang lain
- Path traversal/symlink pada ekstraksi artefak
- Eskalasi hak lewat `stranos-agent`
- Lolos dari isolasi app (systemd sandbox) atau akses ke MariaDB/control plane dari app
- Pencurian sesi, CSRF, XSS pada dashboard
- Kebocoran secret (env var, token, private key)

Model ancaman lengkap: [docs/10_SECURITY.md](docs/10_SECURITY.md).

## Versi yang didukung

Proyek masih pre-alpha; hanya cabang `main` yang menerima perbaikan keamanan.
