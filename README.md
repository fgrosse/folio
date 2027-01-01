<h1 align="center">
    <img src="logo.png" alt="The folio logo: an f next to a stack of coins" height="100"><br>
    folio
</h1>
<p align="center">A terminal-first tracker for the stock you hold and the stock that is still to vest.</p>
<p align="center">
    <a href="https://github.com/fgrosse/folio/releases"><img src="https://img.shields.io/github/tag/fgrosse/folio.svg?label=version&color=brightgreen"></a>
    <a href="https://github.com/fgrosse/folio/actions/workflows/ci.yml"><img src="https://github.com/fgrosse/folio/actions/workflows/ci.yml/badge.svg"></a>
    <a href="https://github.com/fgrosse/folio/blob/main/LICENSE"><img src="https://img.shields.io/badge/license-BSD--3--Clause-blue.svg"></a>
</p>

---

`folio` answers what the web site of the bank or broker behind your equity plan answers, without
logging in there:

- **Current**: what the shares you hold would sell for.
- **Potential**: what the shares that are still to vest, or vested and not released yet, are worth.
- **Total**: the two added up.

It is built for stock that comes from work as RSUs, on a vesting schedule, and also keeps what
those shares cost and what you sold them for. Everything is in a SQLite database on your machine,
and prices come from Yahoo Finance.

## Example

A tour of `folio` on a made-up account: selling shares of a lot, releasing a vest that is due, and
the views of the grants and the sales.

![A tour of folio on a demo account: the details of a lot, selling shares, releasing a vest, and the grants and sales views](demo.gif)

`folio demo` opens an account like this one for you to look around in.

## Usage

### Install

The quickest way is [mise](https://mise.jdx.dev/), which fetches the Go version folio is built with
and runs the build:

```bash
git clone https://github.com/fgrosse/folio
cd folio
mise run install    # fetch Go and the tools used to develop folio, build folio and install it
```

mise may ask you to trust the `mise.toml` of the checkout first (`mise trust`).

This puts the binary at `~/.local/opt/folio/bin/folio`, where it does not depend on the Go that
mise fetched. Add `~/.local/opt/folio/bin` to your `PATH`, or link the binary into a directory that
is on it, to run it as `folio`.

Without mise, any Go from 1.27 on does the same:

```bash
go install github.com/fgrosse/folio/cmd/folio@latest
```

Or build nothing at all: the [releases page][releases] has binaries for Linux, macOS and Windows.
A folio that came from there moves to the next release on its own, with `folio self-update`, on
Linux and macOS.

### Look around with a demo account

```bash
folio demo
```

This opens folio on a made-up account: two grants, the shares released from them, a vest that is
waiting to be released, a sale, and some stock that was bought. `1`-`4` or `tab` switch between the
views, and `q` quits.

Nothing you do there touches a real account, and the demo account is gone again when you quit. It
is a different one every time; `folio demo --seed 7` makes the same one again. To keep a demo
account and come back to it, give it a path: `folio demo ~/folio-demo.db`.

### Enter your own account

A bare `folio` opens your own account, which is empty to begin with. The fastest way to fill it is
the command line, from what your plan's web site shows:

```bash
# A grant: 400 shares over four years, vesting every quarter, more with every year
folio grant "RSU 2025: 400 PANW quarterly 10/20/30/40 from 2026-02-20"

# A vest that has happened: of its 10 shares 6 arrived, worth $380.12 each that day
folio release 2026-02-20 6 @380.12

# Shares you bought yourself
folio lot 15 AAPL 2025-06-02 @201.50

# The rate your vests are taxed at, for an estimate of what they are worth after tax
folio config tax-rate 44.3%

# The rate the gain of a sale is taxed at, for an estimate of what selling would cost
folio config gains-tax-rate 26.4%

folio status
```

Then open `folio` and carry on there. The sections below explain what each of these is.

Every command explains itself: `folio grant --help`, `folio release --help` and the others describe
the syntax they take, with examples, and list their options.

### How it works

An account is made of four things:

- A **grant** is an award of shares that vest over time, such as a grant of RSUs.
- A **vest** is one day on which shares of a grant vest. Vests are what the potential value counts,
  until each is **released** into a lot - with the number of shares that actually arrived, which
  is fewer than vested when some were sold or withheld for tax, and what a share was worth that
  day.
- A **lot** is shares that you hold: a number of shares of one stock, the day they arrived and
  what one of them cost that day. Lots are what the current value counts.
- A **sale** is shares of one lot that were sold on one day, at one price. The lot keeps what it
  was acquired with, and what is left of it is that less its sales. What the sales brought in is
  the money that was realized, which is stated apart from the three values. Sales with the same
  order number are shown as the one **order** they were at your broker.

### The TUI

A bare `folio` opens it. The header of every view has the three values, and the prices they were
worked out from. `1`-`4` or `tab` switch views, `q` quits.

| View | Shows | Keys |
|---|---|---|
| Holdings | Every lot that has shares left, and what they are worth | `a` add a lot, `e` edit, `s` sell shares of it, `space` mark it to sell several in one order, `d` delete, `enter` show its details |
| Vesting | Every vest that has not been released, in the order of their days, and what it is worth before and after tax | `r` release a vest that is due |
| Grants | Every grant, with the shares still to come | `a` add a grant, `d` delete |
| Sales | Every sale, with what it brought in and gained, and the tax on that gain. An order that sold from several lots is one row | `enter` show the lots of an order, `o` set the order number, `space` mark the tax as cleared, or not, `C` clear every sale of that year, `d` delete |

A lot, a grant and a release are typed as one line:

```
12.5 PANW 2026-03-15 @380.12                               a lot: shares, day and cost of a share
Payout: 10 PANW monthly x24 from 2026-01-15                a grant: 10 shares each month, 24 times
RSU 2025: 400 PANW quarterly 10/20/30/40 from 2026-02-20   a grant: 400 shares over four years
6 @380.12                                                  a release: shares that arrived, and their cost
```

In a lot, the day defaults to today and the cost may be left out.

In a grant, the interval is `monthly`, `quarterly` or `yearly`, and the day after `from` is that
of the first vest. With percentages, the shares are those of the whole grant, and each percentage
is the part of them that vests in one year, spread evenly over the vests of that year in whole
shares. A schedule that follows neither rule can be listed vest by vest, see `folio grant --help`.

Selling opens a form with a field each for the shares, the price, the day, the number of the order
at your broker, which may be left out, and notes of several lines. `tab` moves between the fields, `enter` saves, and in the notes, where `enter` starts a new
line, `ctrl+s` does. The note of a sale shows above the Sales table while the sale is selected.

An order at the broker often sells from several lots. Mark them with `space` in the Holdings view and
press `s`: the form then has a field for the shares of each lot, filled in with all it has left, and
the rest once. An empty field leaves its lot out. The line under the fields adds up the shares and
what they bring in, which should be what your broker says. The Sales view shows such an order as one
row, which `enter` opens into a row for each lot, with the day the lot was acquired. `d` and `space`
act on the whole order there, and on one sale in the rows under it. Sales that were entered one by
one become an order when `o` gives them the same number.

The Sales view keeps track of the tax you owe on what you sold. With a rate set by
`folio config gains-tax-rate`, every sale shows the tax on its gain, and the line above the table
adds up what is still owed. Once a tax return is done, `C` on any sale of its year marks them all
as cleared: their tax is checked off with a `✓` and no longer counts as owed. `space` does the same
for one sale, and takes it back.

A vest is taxed as income when it vests, at a rate that depends on the rest of your income and where
you live. folio does not work it out: it takes the rate you set with `folio config tax-rate` for
every vest, and the Vesting view shows what is left of each after tax at that rate.

The shares you hold were taxed when they vested, and selling them is taxed again on what they
gained since. The Holdings view shows that gain for each lot, as how far the price is from what the
lot cost, such as `+4.2%`, in a terminal of 92 columns or more. `enter` shows the details of the
selected lot in a panel next to the table, with its gain in dollars as well. With
`folio config gains-tax-rate`, such as 26.4%, the details also have the tax that selling the lot
today would cost. A lot that lost is not taxed, and its loss is not set against the gain of another
lot.

The three values are the bank's, before tax, unless you set `folio config show-net-summary true`.
Then the header of the TUI shows the potential value after the tax on the vests and the current
value after the tax on the gains, as if you sold everything today. The total is the two added up.
A badge in front of the total says whether the values are `[GROSS]` or `[NET]`. A value whose rate
is not set stays the bank's, and is marked `(gross)` when the other one is net.

`c` opens the configuration from any view, with a row for each key that `folio config` has. `enter`
edits the value of the selected row, and an empty value unsets it. A row with a few values to pick
from, such as true or false, changes with `←` and `→`. Each change is saved right away and shows in
the view behind the dialog.

Prices are fetched when the TUI starts and every five minutes after that. It opens with the last
prices it saw, so it works without a network too.

### The command line

```bash
folio                                              # open the TUI
folio demo                                         # open the TUI on a made-up account
folio lot 12.5 PANW 2026-03-15 @380.12
folio grant "Payout: 10 PANW monthly x24 from 2026-01-15"
folio grant --vests schedule.txt "Payout: PANW"    # the vests listed, "<YYYY-MM-DD> <shares>" a line
folio release 2026-01-15 6 @380.12                 # 6 shares arrived, worth $380.12 each that day
folio config tax-rate 44.3%                        # the rate vests are taxed at
folio config tax-rate                              # print it
folio config gains-tax-rate 26.4%                  # the rate the gain of a sale is taxed at
folio config show-net-summary true                 # show the values after tax in the header of the TUI
folio config color-gains false                     # show the gains without green and red
folio config --unset tax-rate                      # take a value back
folio config                                       # the whole configuration, as YAML
folio config -o json                               # the whole configuration, as JSON
folio status
folio status --json
folio version                                      # which release this is
folio self-update                                  # move to the latest release, after asking
folio self-update -y v1.1.0                        # move to one release, without asking
```

Every verb has a `--help` that says more.

`folio status` prints the three values, and what was realized once something was sold. With
`--json` it prints an object for a status bar widget:

```json
{"current":"3368.13","potential":"7925.00","total":"11293.13","realized":"0.00","realized_gain":"0.00","currency":"USD","unpriced":[]}
```

### Where your data is

The database of your account is `$XDG_DATA_HOME/folio/folio.db`, which is
`~/.local/share/folio/folio.db` unless you set it otherwise. `--db` or the `FOLIO_DB` environment
variable name another one. It is a single SQLite file: copy it to back it up.

Nothing leaves your machine except the symbols of your stock, which are sent to Yahoo Finance to
ask for their prices.

## Limitations

- Quotes come from Yahoo Finance's chart endpoint, which needs no API key but is not an official
  API: it may change or turn requests away without notice, and prices can be delayed.
- Everything is in USD for now.
- A grant and a sale cannot be edited yet, only deleted and entered again.
- `folio self-update` does not update folio on Windows yet ([#44][issue-44]), where a release is
  still installed by hand.
- folio keeps records and adds them up; it is no tax or investment advice.

## Built With

* [Bubble Tea](https://github.com/charmbracelet/bubbletea), [Bubbles](https://github.com/charmbracelet/bubbles) and [Lip Gloss](https://github.com/charmbracelet/lipgloss) - The TUI framework, its components and its styling
* [modernc.org/sqlite](https://gitlab.com/cznic/sqlite) - SQLite without cgo
* [cobra](https://github.com/spf13/cobra) - The commands of the command line
* [decimal](https://github.com/shopspring/decimal) - Shares and prices that add up exactly
* [testify](https://github.com/stretchr/testify) - A simple unit test library
* _[and more][built-with]_

## Development

```bash
mise run install      # build folio and install it to ~/.local/opt/folio/bin, fetching Go, gopls, golangci-lint, vhs and goreleaser
mise run test
mise run lint
mise run git:hooks    # run the tests and the linter before every push
vhs demo.tape         # record the demo of this file again, which needs ffmpeg
```

See `CLAUDE.md` for how the project is built and why it is the way it is, and the
[issues](https://github.com/fgrosse/folio/issues) for what is planned.

## Contributing

Please read [CONTRIBUTING.md](CONTRIBUTING.md) for details on our code of
conduct and on the process for submitting pull requests to this repository.

## Versioning

We use [SemVer](http://semver.org/) for versioning.
All significant (e.g. breaking) changes are documented in the [CHANGELOG.md](CHANGELOG.md).
A list of all available versions can be found at the [releases page][releases], and
[RELEASING.md](RELEASING.md) describes how a release is cut.

## Authors

- **Friedrich Große** - *Initial work* - [fgrosse](https://github.com/fgrosse)
- See also the list of [contributors][contributors] who participated in this project.

## License

This project is licensed under the BSD-3-Clause License - see the [LICENSE](LICENSE) file for details.

[releases]: https://github.com/fgrosse/folio/releases
[issue-44]: https://github.com/fgrosse/folio/issues/44
[contributors]: https://github.com/fgrosse/folio/contributors
[built-with]: go.mod
