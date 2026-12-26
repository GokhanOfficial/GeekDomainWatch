package db

import (
	"database/sql"
	"errors"
	"unicode/utf8"

	"github.com/GokhanOfficial/GeekDomainWatch/internal/domain"
)

var ErrLimit = errors.New("quota reached")
var ErrInput = errors.New("invalid domain settings")
var ErrDuplicate = errors.New("already monitored")

func (s *Store) Add(uid, input string, ssl bool, port int, notes string) (int64, error) {
	name, h, e := domain.ParseInput(input)
	if e != nil || utf8.RuneCountInString(notes) > 500 {
		return 0, ErrInput
	}
	var hosts []string
	if ssl {
		if port < 1 || port > 65535 {
			return 0, ErrInput
		}
		hosts = append(hosts, name)
		if name != h {
			hosts = append(hosts, h)
		}
	}
	var id int64
	e = s.Tx(func(tx *sql.Tx) error {
		p, e := Profile(tx, uid)
		if e != nil {
			return e
		}
		// Checked before the quota so a full account still learns that the name is a duplicate.
		if _, e = One(tx, "SELECT 1 x FROM domains WHERE user_id=? AND name=?", uid, name); e == nil {
			return ErrDuplicate
		} else if !errors.Is(e, sql.ErrNoRows) {
			return e
		}
		if p.Int("domain_count") >= p.Int("domain_limit") || int64(len(hosts)) > p.Int("target_limit") {
			return ErrLimit
		}
		r, e := tx.Exec("INSERT INTO domains(user_id,name,notes,next_check_at,created_at) VALUES(?,?,?,0,unixepoch())", uid, name, notes)
		if e != nil {
			return e
		}
		id, e = r.LastInsertId()
		if e != nil {
			return e
		}
		for _, host := range hosts {
			if _, e = insertTarget(tx, id, host, port); e != nil {
				return e
			}
		}
		return nil
	})
	if e != nil {
		return 0, e
	}
	return id, nil
}

func insertTarget(tx *sql.Tx, id int64, h string, port int) (int64, error) {
	r, e := tx.Exec("INSERT INTO ssl_targets(domain_id,host,port,next_check_at,created_at) VALUES(?,?,?,0,unixepoch())", id, h, port)
	if e != nil {
		return 0, e
	}
	return r.LastInsertId()
}

func (s *Store) AddTarget(uid string, id int64, input string, port int) (int64, error) {
	var target int64
	e := s.Tx(func(tx *sql.Tx) error {
		d, e := One(tx, "SELECT name,(SELECT count(*) FROM ssl_targets WHERE domain_id=domains.id) n FROM domains WHERE id=? AND user_id=?", id, uid)
		if e != nil {
			return e
		}
		h, e := domain.Target(input, d.String("name"))
		if e != nil || port < 1 || port > 65535 {
			return ErrInput
		}
		p, e := Profile(tx, uid)
		if e != nil {
			return e
		}
		if _, e = One(tx, "SELECT 1 x FROM ssl_targets WHERE domain_id=? AND host=? AND port=?", id, h, port); e == nil {
			return ErrDuplicate
		} else if !errors.Is(e, sql.ErrNoRows) {
			return e
		}
		if d.Int("n") >= p.Int("target_limit") {
			return ErrLimit
		}
		target, e = insertTarget(tx, id, h, port)
		return e
	})
	return target, e
}

// Domain is a read-only projection of the latest persisted check. Fetching it
// never schedules network work, including when a result is stale or missing.
func (s *Store) Domain(uid string, id int64) (Row, error) {
	d, e := One(s, "SELECT * FROM domains WHERE user_id=? AND id=?", uid, id)
	if e != nil {
		return nil, e
	}
	d["ssl_targets"], e = Rows(s, "SELECT * FROM ssl_targets WHERE domain_id=? ORDER BY id", id)
	return d, e
}

func affected(r sql.Result, e error) error {
	if e != nil {
		return e
	}
	n, e := r.RowsAffected()
	if e == nil && n == 0 {
		return sql.ErrNoRows
	}
	return e
}

func (s *Store) DeleteTarget(uid string, id, target int64) error {
	return affected(s.Exec("DELETE FROM ssl_targets WHERE id=? AND domain_id=? AND domain_id IN (SELECT id FROM domains WHERE user_id=?)", target, id, uid))
}

func (s *Store) DeleteDomain(uid string, id int64) error {
	return affected(s.Exec("DELETE FROM domains WHERE id=? AND user_id=?", id, uid))
}
