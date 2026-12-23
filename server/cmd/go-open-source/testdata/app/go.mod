module example.com/app

go 1.24

require (
	example.com/bsd v1.2.0
	example.com/mit v0.4.1
	example.com/unused v1.0.0
)

replace (
	example.com/bsd => ../bsd
	example.com/mit => ../mit
	example.com/unused => ../unused
)
