# Command line

| Command | Function | pvmon must be stopped |
| --- | --- | --- |
| `pvmon`, `pvmon serve` | Start the server | |
| `pvmon version` | Show the version | no |
| `pvmon config validate` | Examine the configuration | no |
| `pvmon config export` | Print the configuration as YAML, without secrets | no |
| `pvmon user add <name> [--lang de\|en]` | Add an admin account | yes |
| `pvmon user reset-password <name>` | Set a new password | yes |
| `pvmon user list` | List the accounts | yes |
| `pvmon token create --name <name> [--expires 90d]` | Create an API token | yes |
| `pvmon token list` | List the tokens | yes |
| `pvmon token revoke <id>` | Revoke a token | yes |
| `pvmon profile validate <file>` | Examine profile files | no |
| `pvmon dump --device <id> [--count N] [--interval D] [-o file]` | Record the values of a device | yes |
| `pvmon import-solis --db <file> --map <file>` | [Import a solis database](/guides/import-solis) | yes |
| `pvmon simulate [--setup R1..R7]` | Start with simulated devices | |
| `pvmon data exclude --series <meter>/<channel> --from <t> --to <t> [--yes]` | [Delete wrong data](#correct-data) | yes |
| `pvmon data swap --meter <meter> --from <t> --to <t> [--yes]` | [Swap import and export](#correct-data) | yes |

The option `-config <path>` selects the configuration file. The default is `config.yaml`.

`user add` and `user reset-password` read the password from the first line of the standard
input.

| Exit code | Description |
| --- | --- |
| 0 | Success |
| 1 | Failure |
| 2 | Incorrect command line |

## Correct data

- `data exclude` deletes the stored data of one channel, for example `grid/energy_in`. The
  periods then show as incomplete.
- `data swap` corrects a meter that was wired the wrong way round. It swaps `energy_in` and
  `energy_out` and changes the sign of the power. For new data, also set `reverse` on the
  meter.

Without `--yes`, the command only shows what changes. With `--yes`, it first makes a verified
backup.

`--from` is included and `--to` is not. Use a local date or a time on a quarter hour:
`2026-03-01` or `2026-03-01T14:15`.

Energy from an outage has no exact time. If such a time span is only partly in the range,
`data exclude` deletes all of it, and `data swap` stops.

The commands also stop in these cases, because a part of the range cannot be changed:

- `--from` is before the end of an old sum without times, for example after the retention
  time. The message gives the first possible date.
- A time is inside a day that was imported from solis. Use full days there.

The commands change the meter that you name. The other meters and the netting values stay.
