module highlight

go 1.24.0

require (
	9fans.net/go v0.0.7
	github.com/cptaffe/acme-styles v0.0.0
	go.uber.org/zap v1.27.1
	golang.org/x/sys v0.41.0
)

require (
	github.com/cptaffe/p9srv v0.1.0
	go.uber.org/multierr v1.10.0 // indirect
)

replace 9fans.net/go => ../9fans-go

replace github.com/cptaffe/acme-styles => ../acme-styles

replace github.com/cptaffe/p9srv => ../p9srv
