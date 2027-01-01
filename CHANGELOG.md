# Changelog
All notable changes to this project will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.0.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]
- `mise run install` installs folio to `~/.local/opt/folio/bin/folio` instead of the bin directory of the Go that mise fetched, so it keeps working when that Go is upgraded
- The TUI fills the width of the terminal, however wide, instead of stopping at 120 columns
- `space` in the Holdings view marks lots, and `s` then sells all of them in one order: one form with the shares of each lot, and the price, the day, the order number and the notes once. It adds up the shares and what they bring in, to compare with what the broker says
- The Sales view shows an order that sold from several lots as one row, with its totals and its average price, and `enter` shows its lots. `d` and `space` act on the whole order there
- `o` in the Sales view sets the order number of a sale, which groups sales that were recorded one by one. The form that sells a single lot has a field for the number too

## [v1.2.0] - 2026-12-05
This release is about selling. The Sales view now keeps track of the tax still owed on the gains of
past sales, and plans the next one: say what it should leave after tax and folio picks the shares.
The Holdings view shows at a glance which lots are up and which are down, and folio can now update
itself to the latest release.

- The Sales view shows the tax on the gain of each sale at the `gains-tax-rate`, and the line above the table adds up the tax that is still owed
- `space` in the Sales view marks the tax of a sale as cleared, or takes that back, and `C` clears every sale of the selected sale's year at once
- The Sales table leaves out the price of a share and then the grant in a terminal too narrow for them
- `folio self-update` updates a folio that was installed from a release to the latest one, or to a version that is given, after checking the download against the checksums of the release. `-y` skips the question it asks first. Not on Windows yet.
- The Holdings view colors the gain of each lot: green for a gain, red for a loss, gray for none or one that is not known. The gain of the selected lot is in the color of the selection, where it is easier to read
- `folio config color-gains false` turns those colors off, in the table and in the details of a lot
- `a` in the Sales view plans a sale: type how much it should leave after tax, in euros, and it shows which shares to sell, oldest lot first, with what they bring in, the tax on their gain and the net in euros, at today's price and rate of the dollar, and how much of the shares you hold that is. It records nothing

## [v1.1.0] - 2026-10-06
This release is about tax. folio now estimates what the account is worth after it: what is left of
each vest once it is taxed as income, and what selling a lot today would cost in tax on its gain.
The rates are yours to set, with the new `folio config` or without leaving the TUI.

- `folio config` gets and sets the configuration of the account, prints all of it as YAML or with `-o json`, and takes a value back with `--unset`
- `c` opens the configuration in the TUI, to set and unset its values without leaving it
- `folio config tax-rate` sets the rate vests are taxed at, and the Vesting view shows what each vest is worth after tax
- `folio config gains-tax-rate` sets the rate the gain of a sale is taxed at, and the details of a lot show the tax that selling it would cost
- `folio config show-net-summary true` shows the potential and the current value after tax in the header of the TUI, with a badge that says whether the values are `[GROSS]` or `[NET]`
- The Holdings view shows the gain of each lot since it was acquired, in percent
- `enter` in the Holdings view shows the details of the selected lot next to the table, with what it has gained since it was acquired
- The Holdings view leaves out the gain in a terminal too narrow for it, and the header cuts the prices short where it has no room
- `folio demo` opens on an account with both tax rates set

## [v1.0.0] - 2026-10-02
- Initial release
- Track the shares you hold as lots, with the day they were acquired and what they cost
- Track grants of stock that vest over time, on a monthly, quarterly or yearly schedule or one listed vest by vest
- Release a vest into a lot, with the shares that arrived and what they were worth that day
- Record sales of a lot, with their proceeds, their gain and notes
- Show the current, potential and total value of the account at prices from Yahoo Finance
- A TUI with a view each for holdings, vesting, grants and sales
- The `lot`, `grant`, `release` and `status` commands, and `status --json` for a status bar widget
- `folio demo` to try folio with a made-up account
- `folio version` to print the version of folio

[Unreleased]: https://github.com/fgrosse/folio/compare/v1.2.0...HEAD
[v1.2.0]: https://github.com/fgrosse/folio/compare/v1.1.0...v1.2.0
[v1.1.0]: https://github.com/fgrosse/folio/compare/v1.0.0...v1.1.0
[v1.0.0]: https://github.com/fgrosse/folio/releases/tag/v1.0.0
