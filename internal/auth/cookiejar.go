package auth

import (
	"net"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/wkj2333666/xuetang-cli/internal/model"
)

// PersistJar keeps session cookies across invocations. The map key is the
// effective domain. An empty StoredCookie.Domain denotes a host-only cookie.
type PersistJar struct {
	mu      sync.Mutex
	entries map[string][]model.StoredCookie
}

func NewPersistJar() *PersistJar { return &PersistJar{entries: make(map[string][]model.StoredCookie)} }

func domainMatches(host, domain string) bool {
	return host == domain || (net.ParseIP(host) == nil && strings.HasSuffix(host, "."+domain))
}

func defaultPath(path string) string {
	if i := strings.LastIndex(path, "/"); i > 0 && strings.HasPrefix(path, "/") {
		return path[:i]
	}
	return "/"
}

func (j *PersistJar) SetCookies(u *url.URL, cookies []*http.Cookie) {
	if u.Scheme != "https" && u.Scheme != "http" {
		return
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.entries == nil {
		j.entries = make(map[string][]model.StoredCookie)
	}
	host := strings.TrimSuffix(strings.ToLower(u.Hostname()), ".")
	now := time.Now().UTC()
	for _, c := range cookies {
		if c.Name == "" {
			continue
		}
		domain := host
		sc := model.StoredCookie{Name: c.Name, Value: c.Value, Path: c.Path, Secure: c.Secure, HttpOnly: c.HttpOnly, Expires: c.Expires}
		if c.Domain != "" {
			domain = strings.TrimPrefix(strings.ToLower(c.Domain), ".")
			if !domainMatches(host, domain) {
				continue
			}
			// Do not share cookies above the university or across top-level domains.
			if domain != host && (!strings.Contains(domain, ".") || domain == "edu.cn") {
				continue
			}
			if net.ParseIP(domain) == nil {
				sc.Domain = domain
			}
		}
		if !strings.HasPrefix(sc.Path, "/") {
			sc.Path = defaultPath(u.Path)
		}
		if c.MaxAge > 0 {
			sc.Expires = now.Add(time.Duration(c.MaxAge) * time.Second)
		}
		list := j.entries[domain]
		remove := c.MaxAge < 0 || expired(sc, now)
		i := 0
		for i < len(list) && (list[i].Name != sc.Name || list[i].Path != sc.Path) {
			i++
		}
		switch {
		case i < len(list) && remove:
			list = append(list[:i], list[i+1:]...)
		case i < len(list):
			list[i] = sc
		case !remove:
			list = append(list, sc)
		}
		j.entries[domain] = list
	}
}

func expired(c model.StoredCookie, now time.Time) bool {
	return !c.Expires.IsZero() && !now.Before(c.Expires)
}

func (j *PersistJar) Cookies(u *url.URL) []*http.Cookie {
	if u.Scheme != "https" && u.Scheme != "http" {
		return nil
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	host := strings.TrimSuffix(strings.ToLower(u.Hostname()), ".")
	path := u.Path
	if path == "" {
		path = "/"
	}
	now := time.Now()
	var result []*http.Cookie
	for domain, list := range j.entries {
		if !domainMatches(host, domain) {
			continue
		}
		for _, c := range list {
			if expired(c, now) || (c.Domain == "" && domain != host) || (c.Secure && u.Scheme != "https") {
				continue
			}
			if path != c.Path && !strings.HasPrefix(path, strings.TrimSuffix(c.Path, "/")+"/") {
				continue
			}
			result = append(result, &http.Cookie{Name: c.Name, Value: c.Value, Path: c.Path, Domain: c.Domain, Expires: c.Expires, Secure: c.Secure, HttpOnly: c.HttpOnly})
		}
	}
	sort.SliceStable(result, func(i, k int) bool { return len(result[i].Path) > len(result[k].Path) })
	return result
}

func (j *PersistJar) Export() map[string][]model.StoredCookie {
	j.mu.Lock()
	defer j.mu.Unlock()
	now := time.Now()
	out := make(map[string][]model.StoredCookie)
	for domain, list := range j.entries {
		for _, c := range list {
			if !expired(c, now) {
				out[domain] = append(out[domain], c)
			}
		}
	}
	return out
}

func (j *PersistJar) Import(entries map[string][]model.StoredCookie) {
	next := NewPersistJar()
	for host, list := range entries {
		u := &url.URL{Scheme: "https", Host: host}
		if net.ParseIP(host) != nil {
			u.Host = net.JoinHostPort(host, "443")
		}
		for _, c := range list {
			next.SetCookies(u, []*http.Cookie{{Name: c.Name, Value: c.Value, Path: c.Path, Domain: c.Domain, Expires: c.Expires, Secure: c.Secure, HttpOnly: c.HttpOnly}})
		}
	}
	j.mu.Lock()
	j.entries = next.entries
	j.mu.Unlock()
}
