# Repository Guidelines

Go 製の CLI。使い方は `README.md`、設計の基準は `docs/design.md` にある。振る舞いを変える前に `docs/design.md` を読み、基準を変えたら同じ変更で直す。

## Verification

```sh
go test ./...
go tool -modfile=tools.mod golangci-lint run ./...
```

## Conventions

- CLI のメッセージは英語、ドキュメントは日本語
- 開発ツールは `tools.mod` に `go get -modfile=tools.mod -tool <module>@<version>` で足す。`go.mod` には入れない（本体の依存の版をツールの都合で動かさないため）
- commit: 小文字の conventional prefix（`feat:` `fix:` `docs:` など）と短い英語の要約
