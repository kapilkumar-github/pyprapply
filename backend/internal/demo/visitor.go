package demo

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"time"

	"github.com/jackc/pgx/v5"
)

// CookieName is the visitor's cookie. Only /api/demo routes read it, and it is set for that path only. The signed-in session is a different
// cookie (pypr_session) that these routes never read, and this one is never accepted by RequireUser or RequireVerified.
const CookieName = "pypr_demo"

// CookieLife is how long a visitor is remembered. It is also the window of the per-visitor limits.
const CookieLife = 24 * time.Hour

// visitor is who is using the demo: the cookie's hash, and the guest user that owns what they make.
type visitor struct {
	Hash   []byte
	UserID string
}

func hashToken(t string) []byte { h := sha256.Sum256([]byte(t)); return h[:] }

// visitorOf finds the visitor behind the cookie. With create, a visitor with no cookie (or an old one) is made, along with a guest user, and the
// cookie is set. Without create, someone with no usable cookie gets ok=false.
func (h *Handler) visitorOf(w http.ResponseWriter, r *http.Request, create bool) (v visitor, ok bool, err error) {
	ctx := r.Context()
	if c, cerr := r.Cookie(CookieName); cerr == nil && len(c.Value) == 43 {
		hash := hashToken(c.Value)
		var uid *string
		err := h.db.QueryRow(ctx, `select user_id from demo_visitors where token_hash = $1 and created_at > now() - $2::interval`, hash, CookieLife.String()).Scan(&uid)
		switch {
		case err == nil && uid != nil:
			return visitor{Hash: hash, UserID: *uid}, true, nil
		case err == nil && create:
			// The guest was deleted after its call. The visitor stays, so its tries aren't reset.
			id, gerr := h.newGuest(ctx)
			if gerr != nil {
				return v, false, gerr
			}
			if _, gerr = h.db.Exec(ctx, `update demo_visitors set user_id = $2 where token_hash = $1`, hash, id); gerr != nil {
				return v, false, gerr
			}
			return visitor{Hash: hash, UserID: id}, true, nil
		case err == nil:
			return visitor{Hash: hash}, true, nil
		case !errors.Is(err, pgx.ErrNoRows):
			return v, false, err
		}
	}
	if !create {
		return v, false, nil
	}
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return v, false, err
	}
	token := base64.RawURLEncoding.EncodeToString(raw)
	id, err := h.newGuest(ctx)
	if err != nil {
		return v, false, err
	}
	hash := hashToken(token)
	if _, err := h.db.Exec(ctx, `insert into demo_visitors (token_hash, user_id) values ($1, $2)`, hash, id); err != nil {
		return v, false, err
	}
	http.SetCookie(w, &http.Cookie{Name: CookieName, Value: token, Path: "/api/demo", MaxAge: int(CookieLife.Seconds()),
		HttpOnly: true, Secure: h.cfg.CookieSecure, SameSite: http.SameSiteLaxMode})
	return visitor{Hash: hash, UserID: id}, true, nil
}

// newGuest makes the user that owns a visitor's demo. It can't log in: no session is ever made for it, its password is not a valid hash,
// and its address ends in .invalid, which can't receive mail.
func (h *Handler) newGuest(ctx context.Context) (string, error) {
	var id string
	err := h.db.QueryRow(ctx, `insert into users (name, email, password_hash, is_guest)
		values ('Guest', 'guest-' || gen_random_uuid() || '@demo.invalid', '!', true) returning id`).Scan(&id)
	return id, err
}

// clientIP is the visitor's address, or nil when it can't be known for sure. The API is reached through the web app and a tunnel, so the
// connection's own address is the proxy's. Cloudflare's header is believed only when the connection comes from this machine or a private
// network, where only the proxy can reach the API: a caller on the internet can't set it.
func clientIP(r *http.Request) netip.Addr {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	peer, err := netip.ParseAddr(host)
	if err != nil {
		return netip.Addr{}
	}
	peer = peer.Unmap()
	if peer.IsLoopback() || peer.IsPrivate() {
		if ip, err := netip.ParseAddr(r.Header.Get("CF-Connecting-IP")); err == nil {
			return ip.Unmap()
		}
		return netip.Addr{}
	}
	return peer
}

// ipKey is the key that makes address hashes. It is made once and kept in the database, so a restart doesn't change who is who.
func (h *Handler) ipKey(ctx context.Context) ([]byte, error) {
	h.keyMu.Lock()
	defer h.keyMu.Unlock()
	if h.key != nil {
		return h.key, nil
	}
	fresh := make([]byte, 32)
	if _, err := rand.Read(fresh); err != nil {
		return nil, err
	}
	var key []byte
	if err := h.db.QueryRow(ctx, `insert into demo_secret (id, ip_key) values (true, $1) on conflict (id) do update set id = true returning ip_key`, fresh).Scan(&key); err != nil {
		return nil, err
	}
	h.key = key
	return key, nil
}

// ipHash is a keyed hash of the visitor's address (an IPv6 address by its /64, so rotating inside one network doesn't help), or nil when the
// address is unknown.
func (h *Handler) ipHash(r *http.Request) []byte {
	ip := clientIP(r)
	if !ip.IsValid() {
		return nil
	}
	if ip.Is6() {
		ip = netip.PrefixFrom(ip, 64).Masked().Addr()
	}
	key, err := h.ipKey(r.Context())
	if err != nil {
		return nil
	}
	m := hmac.New(sha256.New, key)
	m.Write(ip.AsSlice())
	return m.Sum(nil)
}
