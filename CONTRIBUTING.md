# Berkontribusi ke Stranos

Terima kasih sudah tertarik. Issue dan PR boleh dalam bahasa Indonesia atau Inggris.

## Sebelum mulai

1. Baca [`README.md`](README.md), [`AGENTS.md`](AGENTS.md), dan dokumen di [`docs/`](docs/) yang relevan. Dokumen itu adalah spesifikasi.
2. Cek [roadmap](docs/15_ROADMAP.md) dan issue yang ada agar tidak tumpang tindih.
3. Untuk perubahan besar atau yang mengubah arsitektur, buka issue diskusi dulu.

## Alur kerja

```
git checkout -b feat/nama-singkat
make test && make lint
git commit -m "feat: deskripsi singkat"
git push origin feat/nama-singkat   # lalu buka Pull Request ke main
```

- Commit memakai [Conventional Commits](https://www.conventionalcommits.org/): `feat`, `fix`, `docs`, `refactor`, `test`, `chore`.
- Satu PR = satu perubahan yang fokus, dengan tes.
- Ubah dokumen di `docs/` bila perilaku, API, atau skema berubah. Keputusan penting dicatat sebagai ADR di [`docs/16_DECISIONS.md`](docs/16_DECISIONS.md).

## Standar

- Kode mengikuti konvensi di [`AGENTS.md`](AGENTS.md) dan [`docs/03_TECH_STACK.md`](docs/03_TECH_STACK.md).
- Wajib ada tes untuk logika kritis (OIDC, ekstraksi arsip, generator unit systemd, state machine release, validasi slug).
- UI dicek di 360px, 768px, 1280px, tema dark, dan navigasi keyboard.
- Jangan menambah dependency berat tanpa alasan; pertimbangkan RAM dan ukuran.

## Keamanan

Laporkan kerentanan secara privat, lihat [`SECURITY.md`](SECURITY.md).

## Lisensi

Dengan berkontribusi, Anda setuju kontribusi dilisensikan di bawah [MIT](LICENSE).
