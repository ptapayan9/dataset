module github.com/ptapayan9/dataset

go 1.27.2

require (
	github.com/jackc/pgx/v5 v5.13.0
	github.com/ptapayan9/dataset/db v0.0.0
	github.com/rs/xid v1.6.0
)

require (
	github.com/jackc/pgpassfile v1.0.0 // indirect
	github.com/jackc/pgservicefile v0.0.0-20240606120523-5a60cdf6a761 // indirect
	github.com/jackc/puddle/v2 v2.2.3 // indirect
	github.com/mfridman/interpolate v0.2.0 // indirect
	github.com/pressly/goose/v3 v3.30.2 // indirect
	go.uber.org/multierr v1.11.0 // indirect
	golang.org/x/sync v0.25.0 // indirect
	golang.org/x/text v0.44.0 // indirect
)

replace github.com/ptapayan9/dataset/db => ./db
