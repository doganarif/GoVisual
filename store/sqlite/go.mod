module github.com/doganarif/govisual/store/sqlite/v2

go 1.24.0

require (
	github.com/doganarif/govisual/v3 v3.0.0-rc.1
	github.com/mattn/go-sqlite3 v1.14.47
)

replace github.com/doganarif/govisual/v3 => ../..
