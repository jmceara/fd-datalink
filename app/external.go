package app

import (
	"time"

	"git.jonis.com.br/jmaurin/fd-datalink/config"
	"git.jonis.com.br/jmaurin/fd-datalink/store"
)

// connOf maps the configuration's database section to a store connection.
func connOf(d config.Database) store.Conn {
	return store.Conn{Host: d.Host, Port: d.Port, Name: d.Name, User: d.User, Password: string(d.Password), TLS: d.TLS,
		Timeout: time.Duration(d.TimeoutSec) * time.Second, MaxConns: d.MaxConns}
}

// openExternal opens MariaDB or PostgreSQL. It does not connect: a database that is down at start only delays
// the storage while the RAM layer holds the messages.
func openExternal(s config.Storage) (store.Backend, error) {
	return store.OpenExternal(s.Backend, connOf(s.Database))
}
