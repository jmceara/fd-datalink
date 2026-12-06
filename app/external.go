package app

import (
	"errors"

	"git.jonis.com.br/jmaurin/fd-datalink/config"
	"git.jonis.com.br/jmaurin/fd-datalink/store"
)

// openExternal opens MariaDB or PostgreSQL.
func openExternal(s config.Storage) (store.Backend, error) {
	return nil, errors.New("the " + s.Backend + " backend is not built into this version")
}
