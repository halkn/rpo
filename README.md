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
| `rpo list [--full-path] [<query>]` | clone の一覧。`<query>` を渡すと、[一致するもの](#絞り込み)だけを近い順に出す |
| `rpo remote [--missing] [--all] [--source github\|azure]` | 自分のリモートリポジトリの一覧。`--missing` で未 clone だけ、`--all` で archived とフォークも含める |
| `rpo get [-u] <spec>` | clone 先のパス。clone 済みなら clone せずにパスだけ出す。`-u` は `git pull --ff-only` も行う |
| `rpo get` | 端末上でだけ、未 clone のリポジトリを選ぶ画面を開く。選んだものを clone し、パスを 1 行ずつ出す |
| `rpo cd [<query>]` | clone のパス。[shell の設定](#shell-の設定)をすると、出力の代わりにそこへ移動する。`<query>` はリポジトリ名・`<owner>/<repo>`・パスの一部。省略すると端末上で clone を選ぶ画面を開く |
| `rpo create [--public] <name>` | GitHub に作り、clone し、`setup` と同じ設定を入れて、パスを出す。既定は private |
| `rpo setup [--dry-run] [<owner>/<repo>]` | 設定を入れた後の状態。`--dry-run` は入れずに今の状態だけを出す。省略時は `origin` のリポジトリ |
| `rpo setup --print-ruleset` | 入れる ruleset の JSON |
| `rpo init bash` | `rpo cd` で移動するための shell 関数 |
| `rpo completion bash\|zsh` | 補完の script |
| `rpo --version` | rpo の版。タグの付いた commit の build なら `v0.2.1` の形 |

`<spec>` は `<owner>/<repo>`、`<host>/<path>`、clone URL（https・ssh・scp 形式）、自分のアカウントのリポジトリ名のどれか。

選ぶ画面のキーは、入力で絞り込み、`↑`/`↓`（`ctrl+p`/`ctrl+n`）で移動、`tab` で複数選択（`get` だけ）、`enter` で決定、`esc` で中止（終了コード 130）。

### 絞り込み

`rpo list <query>` と選ぶ画面は、fzf と同じ規則で絞り込み、近いものから順に並べる。対象は host を除いたパス。

| 入力 | 一致するもの |
| --- | --- |
| `dtf` | 文字がこの順に現れる（`dotfiles`） |
| `rpo halkn` | 全ての語に一致する。順序は問わない |
| `'rpo` / `'rpo'` | `rpo` をそのまま含む / 語として含む |
| `^halkn` / `rpo$` | `halkn` で始まる / `rpo` で終わる |
| `!old` | `old` を含まない |
| `github.com` / `github.com/halkn` | host から始まる名前。`.` を含む語だけ |

大文字を含む語は大文字小文字を区別する。

## 前提

- GitHub: `gh auth login` 済みであること。rpo は gh と同じ場所（`GH_TOKEN`・gh の設定・keyring）から token を読み、保存も表示もしない
- Azure DevOps: `az` と azure-devops 拡張が入り、`az devops configure --defaults organization=<URL>` で既定の organization が設定されていること。`az` が無ければ Azure DevOps は一覧の対象にならない
- `git`

## インストール

[Releases](https://github.com/halkn/rpo/releases) の binary（macOS arm64・Linux amd64）を使う。mise なら `github:halkn/rpo`。

## shell の設定

`~/.bashrc` に書く。

```sh
eval "$(rpo init bash)"
eval "$(rpo completion bash)"
```

bash-completion を使っているなら、2 行目は `~/.local/share/bash-completion/completions/rpo` に置くと、最初の Tab まで読み込まれない。

zsh では補完だけを使える。`~/.zshrc` の `compinit` より後に書く。

```sh
eval "$(rpo completion zsh)"
```

`$fpath` のディレクトリに `_rpo` という名前で置いてもよい。

`rpo get` の補完は、`rpo get`（引数なし）か `rpo remote` が最後に取得した一覧から出す。新しいリポジトリが出ないときは `rpo remote` を実行する。

## 開発

```sh
go test ./...
golangci-lint fmt ./...
golangci-lint run ./...
go tool -modfile=tools.mod goreleaser check
```

Go の版は `go.mod` の `toolchain`、goreleaser の版は `tools.mod`、golangci-lint の版は `.golangci-lint-version` で固定している。lint と format は golangci-lint だけで行う。golangci-lint は `go tool` で入れず、ビルド済みの binary を使う（公式が binary を推奨し、`go tool` での導入は動作を保証していないため）。CI は golangci-lint-action が `.golangci-lint-version` から版を読む。手元は固定版より新しい版でよい。手元で新しい指摘が出たら直し、CI が版の違いで落ちたら `.golangci-lint-version` を上げる。メジャー版が変わるときは設定の互換性が切れるので、手元と CI を同時に上げる。

Go の版を上げたときは `go fix ./...` を流す。CI では走らせない。

検査にできない方針と、採らなかった選択肢は [docs/design.md](docs/design.md)。
