module git.jonis.com.br/jmaurin/fd-datalink

go 1.25.0

require (
	github.com/gorilla/websocket v1.5.3
	github.com/jmceara/fd-sdr v0.0.0
)

require golang.org/x/sys v0.44.0 // indirect

replace github.com/jmceara/fd-sdr => ../fd-sdr
