# ☕ Patawi Coffee Roastery

Aplikasi web mobile-first untuk **Patawi Coffee Roastery** (Purwokerto Utara, Banyumas). Satu aplikasi untuk pembeli (non-member dan member) dan panel admin: katalog, keranjang, checkout, riwayat pesanan, QR Menu, serta pengelolaan produk, stok, dan pesanan.

## Fitur

**Pembeli**
- Katalog 14 varian dengan filter kategori dan tingkat sangrai
- Pilihan ukuran (200 / 500 / 1000 gr) dan profil gilingan
- Harga otomatis: Regular (non-member) atau Member (setelah login)
- Keranjang dan checkout mandiri (nama, no. WA, alamat wajib diisi)
- Riwayat dan status pesanan, QR Menu digital (`/menu`)

**Admin**
- Login admin tunggal, buka/tutup toko
- Pesanan masuk dengan badge Member / Non-Member, ubah status: Baru → Diproses → Siap Kirim/Ambil → Selesai
- Ubah stok cepat (−/+ atau angka), edit harga Regular & Member, tambah/hapus produk

## Teknologi

| Bagian | Teknologi |
|---|---|
| Frontend | React 18, Vite, Tailwind CSS, React Router, Lucide React |
| Backend | Go 1.22, Gin, pgx |
| Database & Auth | Supabase (PostgreSQL, Auth, Realtime, Row Level Security) |

## Struktur Proyek

```
frontend/             React + Vite (UI)
backend/              Go + Gin (REST API, logika bisnis)
supabase/migrations/  001_initial_schema.sql, 002_go_backend.sql
netlify.toml          Konfigurasi deploy frontend
```

**Alur data:** Browser → REST API Go → PostgreSQL Supabase.
Browser juga terhubung ke Supabase, tetapi hanya untuk login (Auth) dan Realtime memakai *anon key*. Service Role Key tidak dipakai.

## Cara Menjalankan

### 1. Siapkan Supabase
1. Buat project di [supabase.com](https://supabase.com).
2. **Authentication → Providers → Email**: matikan *Confirm email*.
3. **Authentication → Users → Add user**: buat akun admin (`admin@patawicoffee.id` + password kuat), centang *Auto Confirm User*.
4. **SQL Editor**: jalankan berurutan
   1. `supabase/migrations/001_initial_schema.sql`
   2. `supabase/migrations/002_go_backend.sql`
5. Catat: **Project URL**, **anon key**, dan **Connection string** (Database → Connect → *Session pooler*).

### 2. Jalankan backend
```bash
cd backend
cp .env.example .env     # isi nilainya
go mod tidy
go run .                 # http://localhost:8080/api/health
```

`backend/.env`:
```env
DATABASE_URL=postgresql://postgres.PROJECTREF:PASSWORD@aws-0-REGION.pooler.supabase.com:5432/postgres
SUPABASE_URL=https://PROJECTREF.supabase.co
SUPABASE_ANON_KEY=isi_anon_key
CORS_ORIGINS=http://localhost:5173
PORT=8080
```

### 3. Jalankan frontend
```bash
cd frontend
cp .env.example .env     # isi nilainya
npm install
npm run dev              # http://localhost:5173
```

`frontend/.env`:
```env
VITE_API_URL=http://localhost:8080
VITE_SUPABASE_URL=https://PROJECTREF.supabase.co
VITE_SUPABASE_ANON_KEY=isi_anon_key
```

Login admin sekali lewat **Akun & Info → Masuk Admin**. Katalog 14 varian akan otomatis tersimpan ke database.

> Jika variabel Supabase/API dikosongkan, frontend berjalan dalam **mode lokal** (data di `localStorage`) untuk demo. Akun uji lokal: admin `admin@patawicoffee.id` / `PatawiAdmin2026!`, member `member@patawicoffee.id` / `Member123!`.

## Deploy

- **Frontend → Netlify:** import repo ini; pengaturan build terbaca dari `netlify.toml`. Isi environment variables `VITE_API_URL`, `VITE_SUPABASE_URL`, `VITE_SUPABASE_ANON_KEY`.
- **Backend → Render / Railway / Fly.io:** gunakan `backend/Dockerfile`. Isi `DATABASE_URL`, `SUPABASE_URL`, `SUPABASE_ANON_KEY`, dan `CORS_ORIGINS` (alamat Netlify Anda).

## Endpoint API

| Akses | Endpoint |
|---|---|
| Publik | `GET /api/products`, `GET /api/settings`, `POST /api/orders`, `POST /api/orders/lookup` |
| Login | `GET /api/me` |
| Admin | `GET /api/admin/orders`, `PATCH /api/admin/orders/:id/status`, `PUT /api/admin/products`, `DELETE /api/admin/products/:id`, `PATCH /api/admin/settings/open` |

## Keamanan

- Harga, total, validasi stok, dan status toko dihitung di server (transaksi atomik).
- Pembeli melihat pesanannya hanya dengan token acak; database hanya menyimpan hash-nya.
- Hak admin ditentukan dari tabel `admin_users`, bukan dari email.
- Jangan commit file `.env`. Hanya `.env.example` yang boleh masuk repo.

## Keterbatasan yang diketahui

- Jika admin mengedit produk tepat saat ada pesanan masuk, stok bisa tertimpa.
- Belum ada rate limiting pada endpoint publik.
- Pembayaran online (QRIS) belum tersedia.

## Kontak

**Patawi Coffee Roastery**
Perum Puri Intan No 91 Pabuaran, Purwokerto Utara, Kab. Banyumas, Jawa Tengah 53171
WhatsApp: +62 813 2755 9999
