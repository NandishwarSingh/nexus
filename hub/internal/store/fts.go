package store

import (
	"github.com/ncruces/go-sqlite3"
	"github.com/ncruces/go-sqlite3/ext/fts5"
)

// Word search is an add-on that every new connection has to load.
func init() { sqlite3.AutoExtension(fts5.Register) }
