package main

import (
	"context"
	"encoding/json"
	"log"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/gin-contrib/cors"
	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/joho/godotenv"
)

type user struct {
	ID    string `json:"id"`
	Email string `json:"email"`
}
type cached struct {
	u   *user
	exp time.Time
}
type App struct {
	db      *pgxpool.Pool
	supaURL string
	anon    string
	mu      sync.Mutex
	cache   map[string]cached
}

func getenv(k, d string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return d
}

func fail(c *gin.Context, code int, msg string) {
	c.AbortWithStatusJSON(code, gin.H{"error": msg})
}

// verify memvalidasi access token Supabase Auth ke server Auth (mendukung semua jenis signing key).
func (a *App) verify(tok string) *user {
	a.mu.Lock()
	c, ok := a.cache[tok]
	a.mu.Unlock()
	if ok && time.Now().Before(c.exp) {
		return c.u
	}
	req, err := http.NewRequest(http.MethodGet, a.supaURL+"/auth/v1/user", nil)
	if err != nil {
		return nil
	}
	req.Header.Set("Authorization", "Bearer "+tok)
	req.Header.Set("apikey", a.anon)
	cl := http.Client{Timeout: 8 * time.Second}
	resp, err := cl.Do(req)
	if err != nil {
		return nil
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil
	}
	var u user
	if json.NewDecoder(resp.Body).Decode(&u) != nil || u.ID == "" {
		return nil
	}
	a.mu.Lock()
	if len(a.cache) > 2000 {
		a.cache = map[string]cached{}
	}
	a.cache[tok] = cached{&u, time.Now().Add(30 * time.Second)}
	a.mu.Unlock()
	return &u
}

func (a *App) auth(required bool) gin.HandlerFunc {
	return func(c *gin.Context) {
		h := c.GetHeader("Authorization")
		if strings.HasPrefix(h, "Bearer ") {
			if u := a.verify(strings.TrimPrefix(h, "Bearer ")); u != nil {
				c.Set("user", u)
			} else if required {
				fail(c, 401, "Token tidak valid")
				return
			}
		} else if required {
			fail(c, 401, "Login diperlukan")
			return
		}
		c.Next()
	}
}

func (a *App) isAdmin(ctx context.Context, id string) bool {
	var ok bool
	err := a.db.QueryRow(ctx, `select exists(select 1 from public.admin_users where user_id=$1::uuid)`, id).Scan(&ok)
	return err == nil && ok
}

func (a *App) adminOnly() gin.HandlerFunc {
	return func(c *gin.Context) {
		u := c.MustGet("user").(*user)
		if !a.isAdmin(c.Request.Context(), u.ID) {
			fail(c, 403, "Akses admin diperlukan")
			return
		}
		c.Next()
	}
}

func main() {
	_ = godotenv.Load()
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" || os.Getenv("SUPABASE_URL") == "" || os.Getenv("SUPABASE_ANON_KEY") == "" {
		log.Fatal("DATABASE_URL, SUPABASE_URL, dan SUPABASE_ANON_KEY wajib diisi")
	}
	pool, err := pgxpool.New(context.Background(), dsn)
	if err != nil {
		log.Fatal(err)
	}
	defer pool.Close()
	a := &App{db: pool, supaURL: strings.TrimRight(os.Getenv("SUPABASE_URL"), "/"), anon: os.Getenv("SUPABASE_ANON_KEY"), cache: map[string]cached{}}

	r := gin.Default()
	r.Use(cors.New(cors.Config{
		AllowOrigins: strings.Split(getenv("CORS_ORIGINS", "http://localhost:5173"), ","),
		AllowMethods: []string{"GET", "POST", "PUT", "PATCH", "DELETE", "OPTIONS"},
		AllowHeaders: []string{"Authorization", "Content-Type"},
		MaxAge:       12 * time.Hour,
	}))
	r.Use(func(c *gin.Context) {
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 1<<20)
		c.Next()
	})
	api := r.Group("/api")
	api.GET("/health", func(c *gin.Context) { c.JSON(200, gin.H{"ok": true}) })
	api.GET("/products", a.products)
	api.GET("/settings", a.settings)
	api.GET("/me", a.auth(true), a.me)
	api.POST("/orders", a.auth(false), a.createOrder)
	api.POST("/orders/lookup", a.lookupOrders)
	adm := api.Group("/admin", a.auth(true), a.adminOnly())
	adm.GET("/orders", a.adminOrders)
	adm.PATCH("/orders/:id/status", a.setStatus)
	adm.PUT("/products", a.putProducts)
	adm.DELETE("/products/:id", a.delProduct)
	adm.PATCH("/settings/open", a.setOpen)
	log.Fatal(r.Run(":" + getenv("PORT", "8080")))
}
