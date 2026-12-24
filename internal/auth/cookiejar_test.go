package auth

import (
	"net/http"
	"net/url"
	"sync"
	"testing"
	"time"
)

func TestPersistJar(t *testing.T) {
	id := &url.URL{Scheme: "https", Host: "id.tsinghua.edu.cn", Path: "/auth/login"}
	learn := &url.URL{Scheme: "https", Host: "learn.tsinghua.edu.cn", Path: "/auth"}
	reg := &url.URL{Scheme: "https", Host: "zhjw.cic.tsinghua.edu.cn", Path: "/"}
	j := NewPersistJar()
	j.SetCookies(id, []*http.Cookie{
		{Name: "local", Value: "id", HttpOnly: true},
		{Name: "shared", Value: "sso", Path: "/", Domain: ".tsinghua.edu.cn", Secure: true, MaxAge: 3600},
		{Name: "expired", Expires: time.Now().Add(-time.Hour)},
		{Name: "wrong", Domain: learn.Host},
	})
	j.SetCookies(learn, []*http.Cookie{{Name: "local", Value: "learn", Path: "/"}})
	saved := j.Export()
	j = NewPersistJar()
	j.Import(saved)
	saved[id.Host][0].Value = "changed"
	if c := j.Cookies(id); len(c) != 2 || c[0].Value != "id" || !c[0].HttpOnly || c[1].Expires.IsZero() {
		t.Fatal(c)
	}
	if c := j.Cookies(learn); len(c) != 2 {
		t.Fatal(c)
	}
	if c := j.Cookies(reg); len(c) != 1 || c[0].Name != "shared" {
		t.Fatal(c)
	}
	id.Path = "/authentic"
	id.Scheme = "http"
	if c := j.Cookies(id); len(c) != 0 {
		t.Fatal(c)
	}
	reg.Host = "other-tsinghua.edu.cn"
	if c := j.Cookies(reg); len(c) != 0 {
		t.Fatal(c)
	}
	j.SetCookies(learn, []*http.Cookie{{Name: "shared", Path: "/", Domain: "tsinghua.edu.cn", MaxAge: -1}})
	if c := j.Cookies(learn); len(c) != 1 || c[0].Value != "learn" {
		t.Fatal(c)
	}
	var wg sync.WaitGroup
	for range 10 {
		wg.Go(func() {
			j.SetCookies(learn, []*http.Cookie{{Name: "parallel", Value: "test"}})
			j.Cookies(learn)
			j.Import(j.Export())
		})
	}
	wg.Wait()
}
