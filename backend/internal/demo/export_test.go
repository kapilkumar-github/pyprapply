package demo

import "net/http"

// Pin changes the pinned resume of a running handler, for tests that only know the resume's id after the database exists.
func (h *Handler) Pin(id string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.cfg.ResumeID = id
	h.owner = ownerCache{}
}

// ClientIPFor is clientIP for a connection from remote carrying a CF-Connecting-IP header, as a string ("" when unknown).
func ClientIPFor(remote, cf string) string {
	r := &http.Request{RemoteAddr: remote, Header: http.Header{}}
	if cf != "" {
		r.Header.Set("CF-Connecting-IP", cf)
	}
	if ip := clientIP(r); ip.IsValid() {
		return ip.String()
	}
	return ""
}
