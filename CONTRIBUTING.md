# Contributing to roborocksdk

Thanks for wanting to help! Bug reports, reports about other vacuum models, docs
fixes and pull requests are all welcome.

## Before you start

- **Bugs and ideas:** open an [issue](https://github.com/karoloslykos/roborocksdk/issues/new/choose)
  first, so we can agree on the approach before you write code.
- **Own another model than the Qrevo?** A "Vacuum report" issue about what works
  is one of the most useful contributions there is.
- **Security issues:** please don't open a public issue. See [SECURITY.md](SECURITY.md).

## Making a change

1. Fork the repo and create a branch from `main`.
2. Make your change, with tests. The repo holds four Go modules (the library at
   the root, `cmd/roborockctl`, `cmd/roborocktui` and `cmd/roborockmcp`); run the
   checks in each one you touched:

   ```sh
   go build ./... && go vet ./... && test -z "$(gofmt -l .)" && go test ./... -race && golangci-lint run ./...
   ```

3. Update the docs under `website/` if you changed behavior, commands or keys.
   Preview them with `pip install zensical && zensical serve`.
4. Open a pull request against `main` and fill in the template.

CI must pass before a pull request is merged. A maintainer reviews and merges it.

## Commit messages

Use [Conventional Commits](https://www.conventionalcommits.org/) subjects, like
the existing history:

```text
feat: add consumables
fix: request the map of a past cleaning in the format vacuums expect
docs: add documentation site
```

## More detail

[Contributing](https://karoloslykos.github.io/roborocksdk/contributing/) on the
docs site covers the repo layout, testing and releases.

By contributing, you agree that your contributions are licensed under the
[MIT License](LICENSE), and to follow the [Code of Conduct](CODE_OF_CONDUCT.md).
