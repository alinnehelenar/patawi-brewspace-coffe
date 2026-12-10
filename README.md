# Patawi Coffee – React/Vite + Go (Gin) + Supabase

```
frontend/   React + Vite + Tailwind + React Router + Lucide  (UI; hanya Supabase Auth & Realtime dgn anon key)
backend/    Go + Gin + pgx   (REST API: validasi pesanan, stok, harga, status, admin; validasi token Supabase Auth)
supabase/migrations/  001_initial_schema.sql (schema asli) · 002_go_backend.sql (migrasi ke backend Go)
```
Alur: Browser → REST API Go → Postgres (Supabase). Browser → Supabase Auth (login) & Realtime (event; dibatasi RLS).
Service Role Key tidak dipakai sama sekali; backend memakai `DATABASE_URL` (hanya di server).

## 1. Supabase
1. Buat project. Auth → Providers → Email: matikan *Confirm email* (atau member harus konfirmasi email dulu).
2. Auth → Users → Add user: `admin@patawicoffee.id` + password kuat (Auto Confirm).
3. SQL Editor: jalankan **001_initial_schema.sql**, lalu **002_go_backend.sql** (berurutan). Jika schema lama sudah pernah dijalankan, cukup jalankan 001 ulang (idempotent) lalu 002. Bagian #10 di 001 mendaftarkan admin; jalankan ulang bila user admin dibuat belakangan.
4. Catat: Project URL, anon key, dan Connection string (Database → Connect → **Session pooler**, IPv4).

## 2. Backend
```
cd backend && cp .env.example .env   # isi DATABASE_URL, SUPABASE_URL, SUPABASE_ANON_KEY
go mod tidy && go run .              # http://localhost:8080/api/health
```
Prasyarat: Go ≥ 1.22. Docker: `docker build -t patawi-api backend`.

## 3. Frontend
```
cd frontend && cp .env.example .env  # VITE_API_URL, VITE_SUPABASE_URL, VITE_SUPABASE_ANON_KEY
npm install && npm run dev           # http://localhost:5173
```
Login Admin sekali → 14 varian katalog otomatis tersimpan. Tanpa 3 variabel cloud, frontend jalan mode lokal (localStorage) untuk demo.

## 4. Deploy
- Backend (Netlify tidak menjalankan Go): Render/Railway/Fly.io memakai `backend/Dockerfile`; set env `DATABASE_URL, SUPABASE_URL, SUPABASE_ANON_KEY, CORS_ORIGINS=https://domain-netlify-anda`.
- Frontend: Netlify (`netlify.toml` di root, base `frontend`). Env: `VITE_API_URL` (URL backend), `VITE_SUPABASE_URL`, `VITE_SUPABASE_ANON_KEY`. **Jangan** isi `VITE_ADMIN_PASSWORD`.

## API
Publik: `GET /api/products` `GET /api/settings` `POST /api/orders` (opsional Bearer → harga member) `POST /api/orders/lookup {tokens}` · Login: `GET /api/me` · Admin: `GET /api/admin/orders` `PATCH /api/admin/orders/:id/status` `PUT /api/admin/products` `DELETE /api/admin/products/:id` `PATCH /api/admin/settings/open`.

## Keterbatasan yang diketahui
- Edit produk oleh admin mengirim seluruh objek produk (termasuk stok); jika pesanan masuk tepat saat admin mengedit data lama, stok bisa tertimpa. Realtime memperbarui tampilan dalam hitungan detik, tetapi belum ada kunci optimistis.
- Belum ada rate limiting pada endpoint publik (`POST /api/orders`); tambahkan di reverse proxy/Cloudflare untuk produksi.
- Tailwind terpasang (preflight dimatikan agar desain lama tidak berubah); komponen lama masih memakai `styles.css`, halaman baru (QR Menu) memakai kelas Tailwind.
