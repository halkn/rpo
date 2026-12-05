# rpo

`$REPO_ROOT` の下に `<host>/<path>` の形で clone を置き、GitHub 側の設定（ruleset・merge 設定・セキュリティ設定）を揃える CLI。GitHub と Azure DevOps の自分のリポジトリから、未 clone のものを選んで clone できる。

```text
$REPO_ROOT/github.com/<owner>/<repo>
$REPO_ROOT/dev.azure.com/<org>/<project>/<repo>
```

## コマンド

| コマンド | stdout |
| --- | --- |
| `rpo root` | `$REPO_ROOT`（未設定なら `~/repos`） |
| `rpo list [--full-path] [<query>]` | clone の一覧。`<query>` は部分一致 |
| `rpo remote [--missing] [--all] [--source github\|azure]` | 自分のリモートリポジトリの一覧。`--missing` で未 clone だけ、`--all` で archived とフォークも含める |
| `rpo get [-u] <spec>` | clone 先のパス。clone 済みなら clone せずにパスだけ出す。`-u` は `git pull --ff-only` も行う |
| `rpo get` | 端末上でだけ、未 clone のリポジトリを選ぶ画面を開く。選んだものを clone し、パスを 1 行ずつ出す |
| `rpo create [--public] <name>` | GitHub に作り、clone し、`setup` と同じ設定を入れて、パスを出す。既定は private |
| `rpo setup [--dry-run] [<owner>/<repo>]` | 設定を入れた後の状態。`--dry-run` は入れずに今の状態だけを出す。省略時は `origin` のリポジトリ |
| `rpo setup --print-ruleset` | 入れる ruleset の JSON |

`<spec>` は `<owner>/<repo>`、`<host>/<path>`、clone URL（https・ssh・scp 形式）、自分のアカウントのリポジトリ名のどれか。

選ぶ画面のキーは、入力で絞り込み、`↑`/`↓`（`ctrl+p`/`ctrl+n`）で移動、`tab` で複数選択、`enter` で clone、`esc` で中止（終了コード 130）。

## 前提

- GitHub: `gh auth login` 済みであること。rpo は gh と同じ場所（`GH_TOKEN`・gh の設定・keyring）から token を読み、保存も表示もしない
- Azure DevOps: `az` と azure-devops 拡張が入り、`az devops configure --defaults organization=<URL>` で既定の organization が設定されていること。`az` が無ければ Azure DevOps は一覧の対象にならない
- `git`

## インストール

[Releases](https://github.com/halkn/rpo/releases) の binary（macOS arm64・Linux amd64）を使う。mise なら `github:halkn/rpo`。

## 開発

```sh
go test ./...
golangci-lint run ./...
go tool -modfile=tools.mod goreleaser check
```

Go の版は `go.mod` の `toolchain`、goreleaser の版は `tools.mod`、golangci-lint の版は `.golangci-lint-version` で固定している。golangci-lint は `go tool` で入れず、ビルド済みの binary を使う（公式が binary を推奨し、`go tool` での導入は動作を保証していないため）。CI は golangci-lint-action が `.golangci-lint-version` から版を読み、その結果を正とする。手元は固定版より新しい版でよい。新しい版で指摘が増えたら、直したうえで `.golangci-lint-version` を上げる。

手元と CI で結果が食い違い、固定版で確かめたいときは、固定版を作業ツリーの `./bin` に入れて使う（macOS・WSL 共通）。

```sh
curl -sSfL https://golangci-lint.run/install.sh | sh -s -- -b ./bin "$(cat .golangci-lint-version)"
./bin/golangci-lint run ./...
```

設計の基準は [docs/design.md](docs/design.md)。
