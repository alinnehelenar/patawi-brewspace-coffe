package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5"
)

type userErr string

func (e userErr) Error() string { return string(e) }

type queryer interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}

var (
	waRe     = regexp.MustCompile(`^[0-9+][0-9 ()-]{6,19}$`)
	idRe     = regexp.MustCompile(`^[A-Za-z0-9_-]{1,40}$`)
	grinds   = map[string]bool{"Biji Utuh": true, "Giling Kasar": true, "Giling Medium": true, "Giling Halus": true}
	methods  = map[string]bool{"Kurir In-House (Gratis ≤ 5 km)": true, "Ambil di Roastery (Self Pick-up)": true}
	statuses = map[string]bool{"Baru": true, "Diproses": true, "Siap Kirim/Ambil": true, "Selesai": true}
	catImg   = map[string]string{"Premium Espresso Blend": "/img/fijne.png", "Komersial Espresso Blend": "/img/mazzel.png", "Robusta": "/img/robusta.png"}
	roasts   = map[string]bool{"Medium Roast": true, "Medium to Dark": true}
)

func randHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}
func hashTok(t string) string { h := sha256.Sum256([]byte(t)); return hex.EncodeToString(h[:]) }
func num(x any) float64      { f, _ := x.(float64); return f }

func (a *App) jsonList(c *gin.Context, sql string, args ...any) {
	rows, err := a.db.Query(c.Request.Context(), sql, args...)
	if err != nil {
		log.Println(err)
		fail(c, 500, "Gagal membaca data")
		return
	}
	defer rows.Close()
	out := []json.RawMessage{}
	for rows.Next() {
		var b []byte
		if rows.Scan(&b) == nil {
			out = append(out, json.RawMessage(b))
		}
	}
	c.JSON(200, out)
}

func isOpen(ctx context.Context, q queryer) bool {
	var b []byte
	if q.QueryRow(ctx, `select value from public.settings where key='open'`).Scan(&b) != nil {
		return true
	}
	var v bool
	if json.Unmarshal(b, &v) != nil {
		return true
	}
	return v
}

func (a *App) products(c *gin.Context) {
	a.jsonList(c, `select data from public.products order by length(id), id`)
}
func (a *App) settings(c *gin.Context) {
	c.JSON(200, gin.H{"open": isOpen(c.Request.Context(), a.db)})
}
func (a *App) me(c *gin.Context) {
	u := c.MustGet("user").(*user)
	c.JSON(200, gin.H{"id": u.ID, "email": u.Email, "is_admin": a.isAdmin(c.Request.Context(), u.ID)})
}

type itemIn struct {
	PID   string `json:"pid"`
	Size  string `json:"size"`
	Grind string `json:"grind"`
	Qty   int    `json:"qty"`
}
type orderIn struct {
	Name   string   `json:"name"`
	WA     string   `json:"wa"`
	Addr   string   `json:"addr"`
	Method string   `json:"method"`
	Note   string   `json:"note"`
	Items  []itemIn `json:"items"`
}

func (a *App) createOrder(c *gin.Context) {
	var in orderIn
	if c.ShouldBindJSON(&in) != nil {
		fail(c, 400, "Data pesanan tidak valid")
		return
	}
	in.Name, in.WA, in.Addr, in.Note = strings.TrimSpace(in.Name), strings.TrimSpace(in.WA), strings.TrimSpace(in.Addr), strings.TrimSpace(in.Note)
	if r := []rune(in.Note); len(r) > 200 {
		in.Note = string(r[:200])
	}
	if n, m := len([]rune(in.Name)), len([]rune(in.Addr)); n < 2 || n > 100 || m < 5 || m > 500 {
		fail(c, 400, "Nama, No. WA/HP, dan Alamat wajib diisi")
		return
	}
	if !waRe.MatchString(in.WA) {
		fail(c, 400, "Nomor WA/HP tidak valid")
		return
	}
	if !methods[in.Method] {
		fail(c, 400, "Metode pengiriman tidak valid")
		return
	}
	if len(in.Items) < 1 || len(in.Items) > 30 {
		fail(c, 400, "Keranjang tidak valid")
		return
	}
	ids := []string{}
	for _, it := range in.Items {
		if it.Qty < 1 || it.Qty > 100 {
			fail(c, 400, "Jumlah pembelian harus 1–100")
			return
		}
		if !grinds[it.Grind] {
			fail(c, 400, "Profil gilingan tidak valid")
			return
		}
		ids = append(ids, it.PID)
	}
	sort.Strings(ids)
	ctx := c.Request.Context()
	member := false
	if u, ok := c.Get("user"); ok {
		member = !a.isAdmin(ctx, u.(*user).ID) // harga member hanya untuk user Supabase Auth non-admin
	}
	oid, tok, err := a.placeOrder(ctx, in, ids, member)
	if err != nil {
		var ue userErr
		if errors.As(err, &ue) {
			fail(c, 400, string(ue))
		} else {
			log.Println(err)
			fail(c, 500, "Terjadi kesalahan server")
		}
		return
	}
	c.JSON(200, gin.H{"id": oid, "token": tok})
}

// placeOrder: satu transaksi atomik; baris produk dikunci (FOR UPDATE), harga & total dihitung server.
func (a *App) placeOrder(ctx context.Context, in orderIn, ids []string, member bool) (string, string, error) {
	tx, err := a.db.Begin(ctx)
	if err != nil {
		return "", "", err
	}
	defer tx.Rollback(ctx)
	if !isOpen(ctx, tx) {
		return "", "", userErr("Toko sedang tutup")
	}
	rows, err := tx.Query(ctx, `select id, data from public.products where id = any($1) order by id for update`, ids)
	if err != nil {
		return "", "", err
	}
	prods := map[string]map[string]any{}
	for rows.Next() {
		var id string
		var b []byte
		m := map[string]any{}
		if err := rows.Scan(&id, &b); err != nil || json.Unmarshal(b, &m) != nil {
			rows.Close()
			return "", "", errors.New("gagal membaca produk")
		}
		prods[id] = m
	}
	rows.Close()
	if rows.Err() != nil {
		return "", "", rows.Err()
	}
	total := 0
	lines := []map[string]any{}
	for _, it := range in.Items {
		p, ok := prods[it.PID]
		if !ok {
			return "", "", userErr("Produk tidak ditemukan")
		}
		sizes, _ := p["sizes"].(map[string]any)
		v, _ := sizes[it.Size].(map[string]any)
		if v == nil {
			return "", "", userErr(fmt.Sprintf("Ukuran %s gr tidak tersedia untuk %v", it.Size, p["name"]))
		}
		stock := int(num(v["stock"]))
		if stock < it.Qty {
			return "", "", userErr(fmt.Sprintf("Stok tidak cukup: %v %s gr", p["name"], it.Size))
		}
		unit := int(num(v["r"]))
		if member {
			unit = int(num(v["m"]))
		}
		v["stock"] = stock - it.Qty
		total += unit * it.Qty
		lines = append(lines, map[string]any{"pid": it.PID, "name": p["name"], "size": it.Size, "grind": it.Grind, "qty": it.Qty, "price": unit})
	}
	for id, m := range prods {
		b, _ := json.Marshal(m)
		if _, err := tx.Exec(ctx, `update public.products set data=$2::jsonb where id=$1`, id, string(b)); err != nil {
			return "", "", err
		}
	}
	oid, tok := "PTW-"+strings.ToUpper(randHex(4)), randHex(32)
	ob, _ := json.Marshal(map[string]any{"id": oid, "time": time.Now().UTC().Format(time.RFC3339), "status": "Baru", "member": member,
		"total": total, "name": in.Name, "wa": in.WA, "addr": in.Addr, "method": in.Method, "note": in.Note, "items": lines})
	if _, err := tx.Exec(ctx, `insert into public.orders(id,data,token_hash) values($1,$2::jsonb,$3)`, oid, string(ob), hashTok(tok)); err != nil {
		return "", "", err
	}
	if err := tx.Commit(ctx); err != nil {
		return "", "", err
	}
	return oid, tok, nil
}

// Pembeli hanya dapat membaca pesanan yang tokennya ia pegang (hash dicocokkan di server).
func (a *App) lookupOrders(c *gin.Context) {
	var in struct {
		Tokens []string `json:"tokens"`
	}
	if c.ShouldBindJSON(&in) != nil {
		fail(c, 400, "Permintaan tidak valid")
		return
	}
	hs := []string{}
	for i, t := range in.Tokens {
		if i < 50 && len(t) >= 32 && len(t) <= 128 {
			hs = append(hs, hashTok(t))
		}
	}
	if len(hs) == 0 {
		c.JSON(200, []any{})
		return
	}
	a.jsonList(c, `select data from public.orders where token_hash = any($1) order by created_at desc`, hs)
}

func (a *App) adminOrders(c *gin.Context) {
	a.jsonList(c, `select data from public.orders order by created_at desc`)
}

func (a *App) setStatus(c *gin.Context) {
	var in struct {
		Status string `json:"status"`
	}
	if c.ShouldBindJSON(&in) != nil || !statuses[in.Status] {
		fail(c, 400, "Status tidak valid")
		return
	}
	tag, err := a.db.Exec(c.Request.Context(), `update public.orders set data=jsonb_set(data,'{status}',to_jsonb($2::text)) where id=$1`, c.Param("id"), in.Status)
	if err != nil {
		log.Println(err)
		fail(c, 500, "Gagal menyimpan")
		return
	}
	if tag.RowsAffected() == 0 {
		fail(c, 404, "Pesanan tidak ditemukan")
		return
	}
	c.JSON(200, gin.H{"ok": true})
}

type sizeIn struct {
	R     int `json:"r"`
	M     int `json:"m"`
	Stock int `json:"stock"`
}
type prodIn struct {
	ID    string            `json:"id"`
	Name  string            `json:"name"`
	Cat   string            `json:"cat"`
	Roast string            `json:"roast"`
	Img   string            `json:"img"`
	Sizes map[string]sizeIn `json:"sizes"`
}

func (a *App) putProducts(c *gin.Context) {
	var in struct {
		Products []prodIn `json:"products"`
	}
	if c.ShouldBindJSON(&in) != nil || len(in.Products) == 0 || len(in.Products) > 100 {
		fail(c, 400, "Data produk tidak valid")
		return
	}
	for i := range in.Products {
		p := &in.Products[i]
		p.Name = strings.TrimSpace(p.Name)
		if !idRe.MatchString(p.ID) || p.Name == "" || len([]rune(p.Name)) > 100 || catImg[p.Cat] == "" || !roasts[p.Roast] || len(p.Sizes) == 0 {
			fail(c, 400, "Data produk tidak valid: "+p.Name)
			return
		}
		if !strings.HasPrefix(p.Img, "/img/") {
			p.Img = catImg[p.Cat]
		}
		for z, s := range p.Sizes {
			if (z != "200" && z != "500" && z != "1000") || s.R < 0 || s.M < 0 || s.Stock < 0 || s.R > 100000000 || s.M > 100000000 || s.Stock > 1000000 {
				fail(c, 400, "Ukuran/harga/stok tidak valid: "+p.Name)
				return
			}
		}
	}
	ctx := c.Request.Context()
	tx, err := a.db.Begin(ctx)
	if err != nil {
		fail(c, 500, "Gagal menyimpan")
		return
	}
	defer tx.Rollback(ctx)
	for _, p := range in.Products {
		b, _ := json.Marshal(p)
		if _, err := tx.Exec(ctx, `insert into public.products(id,data) values($1,$2::jsonb) on conflict (id) do update set data=excluded.data`, p.ID, string(b)); err != nil {
			log.Println(err)
			fail(c, 500, "Gagal menyimpan")
			return
		}
	}
	if tx.Commit(ctx) != nil {
		fail(c, 500, "Gagal menyimpan")
		return
	}
	c.JSON(200, gin.H{"ok": true})
}

func (a *App) delProduct(c *gin.Context) {
	if _, err := a.db.Exec(c.Request.Context(), `delete from public.products where id=$1`, c.Param("id")); err != nil {
		fail(c, 500, "Gagal menghapus")
		return
	}
	c.JSON(200, gin.H{"ok": true})
}

func (a *App) setOpen(c *gin.Context) {
	var in struct {
		Open *bool `json:"open"`
	}
	if c.ShouldBindJSON(&in) != nil || in.Open == nil {
		fail(c, 400, "Permintaan tidak valid")
		return
	}
	if _, err := a.db.Exec(c.Request.Context(), `insert into public.settings(key,value) values('open',to_jsonb($1::boolean)) on conflict (key) do update set value=excluded.value`, *in.Open); err != nil {
		fail(c, 500, "Gagal menyimpan")
		return
	}
	c.JSON(200, gin.H{"ok": true})
}
