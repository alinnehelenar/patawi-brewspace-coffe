-- 002: Logika bisnis (validasi pesanan, stok, status) pindah ke backend Go.
-- Alasan: satu sumber kebenaran + tidak ada jalur tulis langsung dari browser.
-- Backend Go terhubung via DATABASE_URL (role postgres, bypass RLS). Schema 001 TIDAK dirombak.
drop function if exists public.place_order(jsonb);
drop function if exists public.get_my_orders(text[]);
drop function if exists public.admin_set_order_status(text,text);

revoke insert, update, delete on public.products, public.settings from authenticated;
drop policy if exists "products_admin_ins" on public.products;
drop policy if exists "products_admin_upd" on public.products;
drop policy if exists "products_admin_del" on public.products;
drop policy if exists "settings_admin_ins" on public.settings;
drop policy if exists "settings_admin_upd" on public.settings;
drop policy if exists "settings_admin_del" on public.settings;

-- Browser hanya boleh: baca katalog/pengaturan (publik, untuk Realtime) dan baca orders jika admin (Realtime).
create index if not exists orders_token_hash_idx on public.orders(token_hash);
