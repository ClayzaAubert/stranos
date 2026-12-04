// This file keeps `go test ./...` from walking web/node_modules. The web app
// is built with npm, not Go.
module github.com/stranos/stranos/web

go 1.23.0
