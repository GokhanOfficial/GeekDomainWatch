package db

import (
	"database/sql"
	"errors"
	"path/filepath"
	"sync"
	"testing"
)

func TestDomainRepository(t *testing.T) {
	s, e := Open(filepath.Join(t.TempDir(), "x"))
	if e != nil {
		t.Fatal(e)
	}
	defer s.Close()
	for _, u := range []string{"a", "b"} {
		if e = s.User(u, "", false, ""); e != nil {
			t.Fatal(e)
		}
	}
	s.Save(Settings{"default_domain_limit": "1", "default_target_limit": "1"})
	if _, e = s.Add("a", "https://api.example.com", true, 443, ""); !errors.Is(e, ErrLimit) {
		t.Fatal("partial bulk targets")
	}
	id, e := s.Add("a", "example.com", false, 443, "note")
	if e != nil {
		t.Fatal(e)
	}
	if _, e = s.Add("a", "example.net", false, 443, ""); !errors.Is(e, ErrLimit) {
		t.Fatal(e)
	}
	if _, e = s.Domain("b", id); !errors.Is(e, sql.ErrNoRows) {
		t.Fatal("read isolation")
	}
	if _, e = s.AddTarget("a", id, "notexample.com", 443); e == nil {
		t.Fatal("foreign host")
	}
	if _, e = s.AddTarget("b", id, "example.com", 443); e == nil {
		t.Fatal("write isolation")
	}
	if _, e = s.AddTarget("a", id, "example.com", 0); e == nil {
		t.Fatal("port")
	}
	target, e := s.AddTarget("a", id, "api.example.com", 8443)
	if e != nil {
		t.Fatal(e)
	}
	if e = s.DeleteTarget("b", id, target); e == nil {
		t.Fatal("delete isolation")
	}
	d, e := s.Domain("a", id)
	if e != nil || len(d["ssl_targets"].([]Row)) != 1 || d.String("notes") != "note" {
		t.Fatal(d, e)
	}
	if e = s.DeleteTarget("a", id, target); e != nil {
		t.Fatal(e)
	}
	d, e = s.Domain("a", id)
	if e != nil || len(d["ssl_targets"].([]Row)) != 0 {
		t.Fatal(d, e)
	}
	if s.DeleteDomain("b", id) == nil || s.DeleteDomain("a", id) != nil {
		t.Fatal("ownership")
	}
	var wg sync.WaitGroup
	for _, v := range []string{"example.com", "example.org", "example.net"} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, e := s.Add("a", v, false, 443, "")
			if e != nil && !errors.Is(e, ErrLimit) {
				t.Error(e)
			}
		}()
	}
	wg.Wait()
	p, _ := Profile(s, "a")
	if p.Int("domain_count") != 1 {
		t.Fatal("concurrent quota")
	}
}
