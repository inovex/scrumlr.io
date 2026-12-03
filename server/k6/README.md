# k6 load tests

This directory contains k6 load tests to run against the scrumlr backend.

## Installation

To install k6 on your machine follow the [installation guid from k6](https://grafana.com/docs/k6/latest/set-up/install-k6/).
After you installed k6 on your machine, install the packages for the type definitions.
For that run

```bash
yarn install
```

You can also install the k6 extensions either for [VS Code](https://marketplace.visualstudio.com/items?itemName=k6.k6)
or [IntelliJ](https://plugins.jetbrains.com/plugin/16141-k6).

For more information how to setup k6 go tothe [k6 setup documentation](https://grafana.com/docs/k6/latest/set-up/).

## Run k6 tests

The following test suits are available

- [e2e](./src/e2e.ts)
- [websocket-load](./src/websocket-load.ts)

### Run tests

To run k6 tests you can either use the `k6 run` command or start them using `yarn`.
With `yarn` all available test suits are pre configured running against `http://localhost:8080` and collecting no usage data.

#### Usage collection

k6 collects anonymous usage reports with each run of a k6 test. To disable this behaviour either set the environment
variable `K6_NO_USAGE_REPORT` or add the flag `--no-usage-report`.

For more information read the [k6 documentation](https://grafana.com/docs/k6/latest/set-up/usage-collection/).

### e2e test suite

The [e2e](./src/e2e.ts) is configured with one virtual user and one iteration.
It checks most of the available endpoints of the scrumlr backend.
To run these tests run

```bash
yarn e2e
```

This will run the [e2e](./src/e2e.ts) tests suite against `http://localhost:8080`.
If you want to run the tests a *test* deployment change the `BASEURL` through setting the environment variable like

```bash
BASEURL=http://localhost:8080/api yarn e2e
```

### websocket load test

The [websocket-load](./src/websocket-load.ts) test lets many virtual users join the same board.
Every user keeps a websocket to the board open and creates notes and reactions.
The test measures how long it takes until the events of these actions arrive on the websockets of the users and whether events got lost.
It only uses the public api, so it can be used to compare different versions of the backend.

To run the test run

```bash
yarn websocket-load
```

The backend has to allow anonymous users to create boards (`SCRUMLR_ALLOW_ANONYMOUS_BOARD_CREATION=true`).
Joining a board is rate limited per client address.
The test repeats rate limited joins, but all virtual users only get on the board in time if the limit is raised, e.g. `SCRUMLR_JOIN_RATE_LIMIT=10000`.

The test is configured through environment variables

| Variable          | Default | Description                                                    |
| ----------------- | ------- | -------------------------------------------------------------- |
| `VUS`             | `50`    | number of virtual users on the board                           |
| `RAMP_UP`         | `30`    | seconds over which the users join the board                    |
| `DURATION`        | `120`   | seconds the test continues after all users joined              |
| `ACTION_INTERVAL` | `5`     | average seconds between two actions of a user                  |
| `REACTION_RATIO`  | `0.5`   | share of the actions that add a reaction instead of a note     |
| `RECONNECT_DELAY` | `5`     | seconds before a websocket closed by the server is reconnected |
| `GRACE_PERIOD`    | `10`    | seconds a user waits for outstanding events after its last action |
| `KEEP_BOARD`      |         | if set, the board is not deleted after the test                |

```bash
VUS=150 ACTION_INTERVAL=10 yarn websocket-load
```

The most important metrics of the test are

| Metric                      | Description                                                                                  |
| --------------------------- | -------------------------------------------------------------------------------------------- |
| `ws_note_event_latency`     | time between the creation of a note and the arrival of its event at a user                   |
| `ws_reaction_event_latency` | time between adding a reaction and the arrival of its event at the same user                 |
| `ws_notes_missed`           | notes that did not arrive on the websocket of a connected user until the end of the test     |
| `ws_reactions_unconfirmed`  | reactions for which the user did not receive the event until the end of the test             |
| `ws_null_messages`          | `null` messages, sent when the server fails to filter an event                               |
| `ws_server_closes`          | websockets closed by the server, tagged with the close code                                  |
| `ws_client_lag`             | delay of the timers of the virtual users                                                     |

Every event with the notes of a board contains all notes of the board, so the virtual users have to parse a lot of data.
If `ws_client_lag` is high, the load generator is overloaded and the latencies are not caused by the backend alone.
In this case reduce the load or run k6 on a different machine than the backend.
