module github.com/doganarif/govisual/store/postgres/v2

go 1.24.0

require (
	github.com/doganarif/govisual/v3 v3.0.0-rc.1
	github.com/lib/pq v1.12.3
)

replace github.com/doganarif/govisual/v3 => ../..
