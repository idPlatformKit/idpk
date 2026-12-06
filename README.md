# idpk

**IdPlatformKit's CLI.** Its first command, `idpk dev`, runs an app locally from its `app.yaml`. It starts the app's services in containers and gives the app the same environment variables as in the cluster.

```sh
cd my-app                      # an app with an app.yaml, from app-template-go for example
idpk dev -- go run .           # starts Postgres, then runs the app with DATABASE_URL set
```

## Install

```sh
go install github.com/idPlatformKit/idpk/cmd/idpk@latest
```

It needs Docker, or Podman with `IDPK_DOCKER=podman`.

## `idpk dev`

| Command | What it does |
|---|---|
| `idpk dev` | Starts the services of `app.yaml` and waits until they answer. They keep running |
| `idpk dev -- <command>` | Same, then runs the command with the component's environment. Ctrl-C stops the command; the services keep running |
| `idpk dev env` | Prints the component's environment as `export` lines: `eval "$(idpk dev env)"`, or for an IDE's run configuration |
| `idpk dev down` | Removes the app's service containers. The data is kept in a volume, unless `--volumes` |

`-f` reads another `app.yaml`. `-c` picks the component whose environment the command gets. Without `-c`, that's the only component, or else the only exposed one. `-c migrate` gives the environment of the app's migration:

```sh
idpk dev -c migrate -- go run . migrate
idpk dev -c worker -- go run . worker
```

### The same environment as in the cluster

In `app.yaml`, a value can reference a service's outputs: `DATABASE_URL: ${services.db.url}`. In the cluster, the platform's composition function turns this into references to the service's connection Secret. `idpk dev` resolves it **with the same code**: the `appspec` package of [function-app](https://github.com/idPlatformKit/Orchestrator/tree/main/functions/app/appspec). The app gets the same variable names, helpers included (`IDPK_DB_HOST`…), built the same way. Only the values differ: those of the local container.

```sh
$ idpk dev env
export IDPK_DB_DBNAME='app_db'
export IDPK_DB_HOST='127.0.0.1'
export IDPK_DB_PASSWORD='dev'
export IDPK_DB_PORT='32769'
export IDPK_DB_USERNAME='app_db'
export DATABASE_URL='postgres://app_db:dev@127.0.0.1:32769/app_db'
```

### Services

| Type | Local container | Connection |
|---|---|---|
| `postgres` | `postgres:18`, the major version the platform runs | user and database `<app>_<service>`, password `dev`, on `127.0.0.1` and a free port |

Each service is a container named `idpk-<app>-<service>`, with a volume of the same name, published on `127.0.0.1` only. `idpk dev` reuses a running container, and starts a stopped one. Docker may give it another port after a restart: run the app through `idpk dev`, or `eval "$(idpk dev env)"` again.

## Limits

- **Only what `app.yaml` declares**: the app runs from its sources, not from its image, and the components aren't started for you. Run each one through `idpk dev -c <component> -- …`.
- **The local Postgres is `postgres:<major>`**, the platform server's major (its exact version is pinned in the Orchestrator, [#74](https://github.com/idPlatformKit/Orchestrator/issues/74)). CI fails when the two majors differ: an upgrade of the platform's major changes `internal/dev/services.go` too.
- OpenBao secrets in `env` aren't in the `App` yet. When they are, `idpk dev` will need development values, declared in the app's repository.
- Against the cluster (the app running locally with its staging services), `idpk dev --remote`, is planned with the inner loop of [#33](https://github.com/idPlatformKit/Orchestrator/issues/33).
- A command run through `idpk dev -- …` doesn't read from the terminal. It runs in its own process group, so that Ctrl-C and SIGTERM reach the program `go run` builds, which `go run` doesn't pass signals on to.

## License

[Apache 2.0](LICENSE)
