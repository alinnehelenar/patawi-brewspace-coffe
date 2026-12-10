-- ============================================================
-- Patawi Coffee Roastery – schema Supabase FINAL (idempotent, aman dijalankan ulang)
-- Cocok untuk: Data API ON, auto-grant OFF, auto-RLS ON.
-- Jalankan seluruh file di Supabase → SQL Editor.
-- ============================================================

-- 0) Bersihkan fungsi/policy versi lama
drop function if exists public.place_order(jsonb);
drop function if exists public.get_my_orders(text[]);
drop policy if exists "katalog publik" on public.products;
drop policy if exists "products_read_all" on public.products;
drop policy if exists "products_admin_ins" on public.products;
drop policy if exists "products_admin_upd" on public.products;
drop policy if exists "products_admin_del" on public.products;
drop policy if exists "toko publik"    on public.settings;
drop policy if exists "admin products" on public.products;
drop policy if exists "admin settings" on public.settings;
drop policy if exists "admin orders"   on public.orders;

-- 1) Tabel
create table if not exists public.products(id text primary key, data jsonb not null);
create table if not exists public.settings(key text primary key, value jsonb not null);
create table if not exists public.orders(
  id text primary key, data jsonb not null,
  created_at timestamptz not null default now());
alter table public.orders add column if not exists token_hash text not null default '';
alter table public.orders alter column token_hash drop default;
create table if not exists public.admin_users(
  user_id uuid primary key references auth.users(id) on delete cascade);

alter table public.products    enable row level security;
alter table public.settings    enable row level security;
alter table public.orders      enable row level security;
alter table public.admin_users enable row level security;   -- tanpa policy & tanpa grant = tertutup

insert into public.settings(key,value) values ('open','true'::jsonb) on conflict (key) do nothing;

-- 2) is_admin(): admin = user yang terdaftar di admin_users (bukan sekadar cocok email)
create or replace function public.is_admin() returns boolean
language sql stable security definer set search_path = public as
$$ select exists(select 1 from public.admin_users where user_id = auth.uid()) $$;

-- 3) GRANT (wajib karena auto-grant OFF)
grant usage on schema public to anon, authenticated;
revoke all on public.products, public.settings, public.orders, public.admin_users from anon, authenticated;
grant select on public.products, public.settings to anon, authenticated;            -- katalog publik
grant insert, update, delete on public.products, public.settings to authenticated;  -- dibatasi RLS: admin saja
grant select on public.orders to authenticated;                                     -- dibatasi RLS: admin saja
-- orders: TIDAK ada insert/update/delete langsung; hanya lewat fungsi di bawah.

-- 4) Policy RLS
create policy "products_read_all"    on public.products for select to anon, authenticated using (true);
create policy "products_admin_ins"   on public.products for insert to authenticated with check (public.is_admin());
create policy "products_admin_upd"   on public.products for update to authenticated using (public.is_admin()) with check (public.is_admin());
create policy "products_admin_del"   on public.products for delete to authenticated using (public.is_admin());
create policy "products_read_all"    on public.products for select to anon, authenticated using (true);

drop policy if exists "settings_read_all"  on public.settings;
drop policy if exists "settings_admin_ins" on public.settings;
drop policy if exists "settings_admin_upd" on public.settings;
drop policy if exists "settings_admin_del" on public.settings;
create policy "settings_read_all"  on public.settings for select to anon, authenticated using (true);
create policy "settings_admin_ins" on public.settings for insert to authenticated with check (public.is_admin());
create policy "settings_admin_upd" on public.settings for update to authenticated using (public.is_admin()) with check (public.is_admin());
create policy "settings_admin_del" on public.settings for delete to authenticated using (public.is_admin());

drop policy if exists "orders_admin_read" on public.orders;
create policy "orders_admin_read" on public.orders for select to authenticated using (public.is_admin());

-- 5) place_order: validasi & harga dihitung di SERVER (atomik, satu transaksi)
create or replace function public.place_order(p jsonb) returns jsonb
language plpgsql security definer set search_path = public as $$
declare
  it jsonb; prod public.products%rowtype; v jsonb; q int; unit int; tot int := 0;
  lines jsonb := '[]'::jsonb; is_member boolean;
  nm text; wa text; ad text; mt text; nt text; oid text; tok text;
begin
  if jsonb_typeof(p) is distinct from 'object' then raise exception 'Data pesanan tidak valid'; end if;
  if not coalesce((select (value)::boolean from public.settings where key='open'), true) then
    raise exception 'Toko sedang tutup'; end if;

  nm := btrim(coalesce(p->>'name','')); wa := btrim(coalesce(p->>'wa',''));
  ad := btrim(coalesce(p->>'addr','')); mt := coalesce(p->>'method','');
  nt := left(btrim(coalesce(p->>'note','')), 200);
  if length(nm) not between 2 and 100 or length(ad) not between 5 and 500 then
    raise exception 'Nama, No. WA/HP, dan Alamat wajib diisi'; end if;
  if wa !~ '^[0-9+][0-9 ()-]{6,19}$' then raise exception 'Nomor WA/HP tidak valid'; end if;
  if mt not in ('Kurir In-House (Gratis ≤ 5 km)','Ambil di Roastery (Self Pick-up)') then
    raise exception 'Metode pengiriman tidak valid'; end if;
  if jsonb_typeof(p->'items') is distinct from 'array'
     or jsonb_array_length(p->'items') not between 1 and 30 then
    raise exception 'Keranjang tidak valid'; end if;

  is_member := auth.uid() is not null and not public.is_admin();

  -- kunci baris produk berurutan (hindari deadlock antar pesanan)
  perform 1 from public.products
   where id in (select e->>'pid' from jsonb_array_elements(p->'items') e) order by id for update;

  for it in select * from jsonb_array_elements(p->'items') loop
    if jsonb_typeof(it) is distinct from 'object' then raise exception 'Item tidak valid'; end if;
    if coalesce(it->>'qty','') !~ '^[0-9]{1,3}$' then raise exception 'Jumlah pembelian tidak valid'; end if;
    q := (it->>'qty')::int;
    if q < 1 or q > 100 then raise exception 'Jumlah pembelian harus 1–100'; end if;
    if coalesce(it->>'grind','') not in ('Biji Utuh','Giling Kasar','Giling Medium','Giling Halus') then
      raise exception 'Profil gilingan tidak valid'; end if;

    select * into prod from public.products where id = it->>'pid';
    if not found then raise exception 'Produk tidak ditemukan'; end if;
    v := prod.data->'sizes'->(it->>'size');
    if v is null then raise exception 'Ukuran % gr tidak tersedia untuk %', it->>'size', prod.data->>'name'; end if;
    if coalesce((v->>'stock')::int,0) < q then
      raise exception 'Stok tidak cukup: % % gr', prod.data->>'name', it->>'size'; end if;

    unit := case when is_member then (v->>'m')::int else (v->>'r')::int end;
    update public.products
       set data = jsonb_set(data, array['sizes', it->>'size', 'stock'], to_jsonb((v->>'stock')::int - q))
     where id = prod.id;
    tot := tot + unit * q;
    lines := lines || jsonb_build_array(jsonb_build_object(
      'pid',prod.id,'name',prod.data->>'name','size',it->>'size','grind',it->>'grind','qty',q,'price',unit));
  end loop;

  oid := 'PTW-' || upper(substr(replace(gen_random_uuid()::text,'-',''),1,8));
  tok := replace(gen_random_uuid()::text || gen_random_uuid()::text, '-', '');   -- token akses ±244 bit
  insert into public.orders(id, data, token_hash) values (oid,
    jsonb_build_object('id',oid,'time',to_char(now() at time zone 'utc','YYYY-MM-DD"T"HH24:MI:SS"Z"'),
      'status','Baru','member',is_member,'total',tot,'name',nm,'wa',wa,'addr',ad,'method',mt,'note',nt,'items',lines),
    encode(sha256(convert_to(tok,'utf8')),'hex'));
  return jsonb_build_object('id', oid, 'token', tok);   -- token asli hanya dikirim sekali ke pembeli
end $$;

-- 6) Pembeli membaca pesanannya HANYA dengan token rahasia (hash dicocokkan di server)
create or replace function public.get_my_orders(tokens text[]) returns setof jsonb
language sql stable security definer set search_path = public as $$
  select o.data from public.orders o
   where o.token_hash = any (
     select encode(sha256(convert_to(t,'utf8')),'hex')
       from unnest((select coalesce(tokens,'{}'::text[])[1:50])) t where length(t) >= 32)
   order by o.created_at desc
$$;

-- 7) Admin mengubah status pesanan (satu-satunya jalur tulis ke orders)
create or replace function public.admin_set_order_status(oid text, st text) returns void
language plpgsql security definer set search_path = public as $$
begin
  if not public.is_admin() then raise exception 'Akses ditolak'; end if;
  if st not in ('Baru','Diproses','Siap Kirim/Ambil','Selesai') then raise exception 'Status tidak valid'; end if;
  update public.orders set data = jsonb_set(data,'{status}',to_jsonb(st)) where id = oid;
  if not found then raise exception 'Pesanan tidak ditemukan'; end if;
end $$;

-- 8) Hak eksekusi fungsi
revoke all on function public.is_admin()                         from public, anon, authenticated;
revoke all on function public.place_order(jsonb)                 from public, anon, authenticated;
revoke all on function public.get_my_orders(text[])              from public, anon, authenticated;
revoke all on function public.admin_set_order_status(text,text)  from public, anon, authenticated;
grant execute on function public.is_admin()                        to anon, authenticated;  -- dipakai policy & frontend
grant execute on function public.place_order(jsonb)                to anon, authenticated;
grant execute on function public.get_my_orders(text[])             to anon, authenticated;
grant execute on function public.admin_set_order_status(text,text) to authenticated;        -- cek is_admin() di dalam

-- 9) Realtime (katalog, stok, status toko, pesanan). Event orders hanya diterima admin (RLS).
do $$ declare t text; begin
  foreach t in array array['products','orders','settings'] loop
    begin execute format('alter publication supabase_realtime add table public.%I', t);
    exception when duplicate_object then null; end;
  end loop;
end $$;

-- 10) Daftarkan admin. Jalankan SETELAH membuat user admin di Authentication → Users
--     (aman dijalankan berulang). Ganti email jika perlu.
insert into public.admin_users(user_id)
  select id from auth.users where email = 'admin@patawicoffee.id' on conflict do nothing;
