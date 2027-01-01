package tui

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/table"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/shopspring/decimal"

	"github.com/fgrosse/folio/internal/portfolio"
)

// Column widths of the Holdings table. Every column except the grant a lot is from is bounded by
// its own content, so that is the one that flexes to fill whatever room the window leaves. Not every
// column is in every window: the ones that say what the others imply are left out of a window too
// narrow for them, which is what HoldingsModel.layout decides.
const (
	// dayColumnWidth fits a day written as YYYY-MM-DD.
	dayColumnWidth = 10

	// sharesColumnWidth fits a number of shares up to 9,999,999, or fewer with a fraction.
	sharesColumnWidth = 10

	// priceColumnWidth fits the price of one share up to $99,999.99, which is what both its cost
	// and its price now are.
	priceColumnWidth = 10

	// gainColumnWidth fits how far a price is from a cost, in percent, up to +9999.9%.
	gainColumnWidth = 8

	// valueColumnWidth fits a value up to $9,999,999.99, which is as much as the header's total
	// will ever have to add up.
	valueColumnWidth = 14

	// holdingsColumnsWidth is what the columns that are always there occupy, other than the grant
	// and with their padding.
	holdingsColumnsWidth = dayColumnWidth + symbolColumnWidth + sharesColumnWidth + 2*priceColumnWidth + valueColumnWidth +
		6*cellPadding

	// grantColumnMinWidth is the least the column of the grant is left with by a column that is not
	// always there: what it has in the narrowest window, with none of them.
	grantColumnMinWidth = minTableWidth - holdingsColumnsWidth - cellPadding

	// gainColumn is where the gain stands among all the columns, for leaving it out.
	gainColumn = 6

	// saleFormWidth is how many columns a field of the form that records a sale occupies, and
	// saleNoteLines how many lines its notes have room for before they scroll.
	saleFormWidth = 44
	saleNoteLines = 3

	// orderLotLabelWidth is what the day and the grant of a lot have room for in front of its field
	// in the form of several lots, which then still fits into the narrowest window.
	orderLotLabelWidth = 24

	// lotPlaceholder shows how a lot is written, in the empty field of the dialog that takes one.
	lotPlaceholder = "12.5 PANW 2026-03-15 @380.12"

	// noValue stands where a cost, price or value would be if it was known.
	noValue = "-"
)

// A HoldingsModel is the Holdings view: every lot of the account, with what it is worth at the
// latest price of its stock.
type HoldingsModel struct {
	store     Store
	quoter    portfolio.Quoter // where fresh prices come from
	style     Style
	keys      keyMap
	table     table.Model
	width     int              // width of the table, which the header line is spread across
	showGain  bool             // the window has room for the column of the gain
	now       func() time.Time // the clock that says what today is
	portfolio Portfolio        // the account as it was last loaded
	lots      []portfolio.Lot  // the lots on display, as the table shows them: those with shares left
	marked    map[int]bool     // the IDs of the lots to sell in one order
	markErr   error            // why the last key did not mark a lot, nil unless it was refused
	err       error            // why the last load failed or had no fresh quotes, nil unless it did

	refreshInterval time.Duration   // how long the quotes are left alone before they are fetched again
	refreshing      bool            // a RefreshQuotesMsg is on its way, so no load needs to schedule another
	input           *InputDialog    // the dialog that adds or edits a lot, nil unless it is open
	confirm         *ConfirmDialog  // the dialog asking whether to delete a lot, nil unless it is open
	form            *FormDialog     // the form that records a sale, nil unless it is open
	formLots        []portfolio.Lot // the lots the open form sells, which its first fields are the shares of
	details         bool            // the flyout with the details of the selected lot is open
}

// RefreshQuotesMsg asks the view to fetch the quotes again, which it does every refreshInterval.
type RefreshQuotesMsg struct{}

// SaveSalesMsg reports that the form was confirmed with a sale of shares of a lot, or with one for
// each lot of an order. The sales have not been saved yet; that is up to whoever receives them.
type SaveSalesMsg struct {
	sales []portfolio.Sale
}

// DeleteLotMsg reports that the user confirmed deleting the lot with the given ID.
type DeleteLotMsg struct {
	id int
}

// SaveLotMsg reports that the dialog was confirmed with the spec of a lot. The lot has not been saved
// yet; that is up to whoever receives it. A new lot has no ID, and an edited one keeps its own.
type SaveLotMsg struct {
	lot portfolio.Lot
}

// NewHoldingsModel returns the Holdings view over store, rendered in style. It is the view that
// keeps the prices fresh, with the quotes it fetches from quoter.
func NewHoldingsModel(store Store, quoter portfolio.Quoter, style Style) *HoldingsModel {
	m := &HoldingsModel{
		store:  store,
		quoter: quoter,
		style:  style,
		keys:   defaultKeyMap(),
		now:    time.Now,
		marked: make(map[int]bool),
		// Often enough to follow a trading day, and seldom enough for a source of quotes that is
		// not an official API to put up with.
		refreshInterval: 5 * time.Minute,
		// A real width arrives with the first WindowSizeMsg, which Bubble Tea sends at startup.
		// Until then the narrowest supported layout is the safest thing to hold.
		width: minTableWidth,
	}
	m.table = newTable(style, m.columns())

	return m
}

// layout decides which columns the table has room for at its width and sets it up with those, and
// with the rows of the portfolio to match. The gain is the one column that is not always there. The
// tax on it has none however wide the window is: it is a detail of a lot, which the flyout has. The
// selection stays on the row it was on.
func (m *HoldingsModel) layout() {
	room := m.grantColumnWidth() - grantColumnMinWidth
	m.showGain = room >= gainColumnWidth+cellPadding

	// The table renders as soon as it is given columns or rows, and panics over a row with more
	// cells than it has columns. So the rows go before the columns change and come back after.
	cursor := m.table.Cursor()
	m.table.SetRows(nil)
	m.table.SetColumns(m.columns())
	m.updateRows()
	m.table.SetCursor(cursor)
	m.renderRows() // for the selection that is back on its row
}

// grantColumnWidth is what the columns that are always there leave to the column of the grant.
func (m *HoldingsModel) grantColumnWidth() int {
	return m.width - holdingsColumnsWidth - cellPadding
}

// shown returns those of cells, which are one for every column of the table, whose columns the
// window has room for. It is what keeps the columns and the cells of a row the same in number.
func shown[T any](m *HoldingsModel, cells []T) []T {
	cells = slices.Clone(cells)
	if !m.showGain {
		cells = slices.Delete(cells, gainColumn, gainColumn+1)
	}

	return cells
}

// columns returns the table's columns, the column of the grant taking whatever the width leaves. The
// titles of the number columns are padded like the numbers under them, so that they end where the
// numbers do.
func (m *HoldingsModel) columns() []table.Column {
	grantWidth := m.grantColumnWidth()
	if m.showGain {
		grantWidth -= gainColumnWidth + cellPadding
	}

	return shown(m, []table.Column{
		{Title: "Acquired", Width: dayColumnWidth},
		{Title: "Symbol", Width: symbolColumnWidth},
		{Title: "From", Width: grantWidth},
		{Title: fmt.Sprintf("%*s", sharesColumnWidth, "Shares"), Width: sharesColumnWidth},
		{Title: fmt.Sprintf("%*s", priceColumnWidth, "Cost"), Width: priceColumnWidth},
		{Title: fmt.Sprintf("%*s", priceColumnWidth, "Price"), Width: priceColumnWidth},
		{Title: fmt.Sprintf("%*s", gainColumnWidth, "Gain"), Width: gainColumnWidth},
		{Title: fmt.Sprintf("%*s", valueColumnWidth, "Value"), Width: valueColumnWidth},
	})
}

// Title implements ViewModel by naming the view in the app's tab bar.
func (m *HoldingsModel) Title() string {
	return "Holdings"
}

// CapturesKeys implements KeyCapturer: while a dialog is open the keyboard belongs to it, down to
// the keys that would otherwise switch views. The digits are the shares of the lot being typed.
func (m *HoldingsModel) CapturesKeys() bool {
	return m.input != nil || m.confirm != nil || m.form != nil
}

// Init implements tea.Model by loading the portfolio as the store has it, which is on screen at
// once, and fetching fresh quotes for it at the same time, which takes as long as the network does
// and loads the portfolio a second time.
func (m *HoldingsModel) Init() tea.Cmd {
	return tea.Batch(
		loadPortfolioCmd(m.store),
		refreshQuotesCmd(m.store, m.quoter),
	)
}

// Update implements tea.Model by fitting the table to the window, filling it with the lots of the
// portfolio once it is loaded, and moving the selection through it.
func (m *HoldingsModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.KeyPressMsg:
		return m.handleKeyPress(msg)
	case tea.WindowSizeMsg:
		m.width = tableWidth(msg.Width)
		m.layout()
		m.table.SetWidth(m.width)
		m.table.SetHeight(msg.Height - chromeHeight)
		return m, nil
	case PortfolioLoadedMsg:
		return m.handlePortfolioLoaded(msg)
	case RefreshQuotesMsg:
		m.refreshing = false
		return m, refreshQuotesCmd(m.store, m.quoter)
	case SaveLotMsg:
		m.input = nil
		return m, m.saveLotCmd(msg.lot)
	case InputCanceledMsg:
		m.input = nil
		return m, nil
	case DeleteLotMsg:
		m.confirm = nil
		return m, m.deleteLotCmd(msg.id)
	case ConfirmCanceledMsg:
		m.confirm = nil
		return m, nil
	case SaveSalesMsg:
		m.form = nil
		return m, m.saveSalesCmd(msg.sales)
	case FormCanceledMsg:
		m.form = nil
		return m, nil
	}

	// Whatever the view does not handle may be an open dialog's, such as its cursor's blink ticks.
	if m.input != nil {
		return m, m.input.Update(msg)
	}
	if m.form != nil {
		cmd := m.form.Update(msg)
		m.updateOrderTotal()
		return m, cmd
	}

	return m, nil
}

// handlePortfolioLoaded takes over the portfolio that was loaded and fills the table with its lots.
// A load that failed leaves the one on display where it is, and its error to the header. Either way
// it sees to it that the quotes are fetched again in a while.
func (m *HoldingsModel) handlePortfolioLoaded(msg PortfolioLoadedMsg) (tea.Model, tea.Cmd) {
	if msg.sold {
		clear(m.marked)
		m.renderRows() // also if the load failed, which leaves the rows as they are
	}

	m.err = msg.err
	if msg.err == nil {
		// Quotes that could not be refreshed do not make the portfolio any less the latest there is.
		m.err = msg.quotesErr
		m.portfolio = msg.portfolio
		m.updateRows()
	}

	return m, m.scheduleRefreshCmd()
}

// scheduleRefreshCmd returns a command that sends a RefreshQuotesMsg once the refresh interval has
// passed, or nil if one is on its way already: loads come from saving, deleting and refreshing
// alike, and a timer for each would have the quotes fetched ever more often.
func (m *HoldingsModel) scheduleRefreshCmd() tea.Cmd {
	if m.refreshing {
		return nil
	}

	m.refreshing = true
	return tea.Tick(m.refreshInterval, func(time.Time) tea.Msg { return RefreshQuotesMsg{} })
}

// handleKeyPress quits on the quit keys, opens the dialog for a new lot on the add key and for the
// selected one on the edit key, the form for a sale of its shares on the sell key, asks whether to
// delete the selected lot on the delete key, marks it to be sold with others on the mark key, and hands every other key to the table, which moves
// the selection. While a dialog is open, every key is the dialog's.
func (m *HoldingsModel) handleKeyPress(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	if m.input != nil {
		return m, m.input.HandleKeyPress(msg)
	}
	if m.confirm != nil {
		return m, m.confirm.HandleKeyPress(msg)
	}
	if m.form != nil {
		cmd := m.form.HandleKeyPress(msg)
		m.updateOrderTotal()
		return m, cmd
	}

	m.markErr = nil
	switch {
	case key.Matches(msg, m.keys.Quit):
		return m, tea.Quit
	case key.Matches(msg, m.keys.Delete):
		return m.askToDelete()
	case key.Matches(msg, m.keys.Sell):
		return m.openSale()
	case key.Matches(msg, m.keys.Add):
		m.input = NewInputDialog("New lot", lotPlaceholder, m.newLot, dialogWidth, m.style)
		return m, m.input.Init()
	case key.Matches(msg, m.keys.Edit):
		return m.editSelected()
	case key.Matches(msg, m.keys.Details):
		// Without a lot to select there are no details to open, as there is nothing to edit.
		i := m.table.Cursor()
		m.details = !m.details && i >= 0 && i < len(m.lots)
		return m, nil
	case key.Matches(msg, m.keys.Mark):
		m.markSelected()
		return m, nil
	case key.Matches(msg, m.keys.Close):
		// The details are in front of the table, so they are what the first esc closes.
		if !m.details {
			clear(m.marked)
			m.renderRows()
		}
		m.details = false
		return m, nil
	}

	selected := m.table.Cursor()
	var cmd tea.Cmd
	m.table, cmd = m.table.Update(msg)
	if m.table.Cursor() != selected {
		m.renderRows() // the gains are colored except on the selected row, which just moved
	}

	return m, cmd
}

// markSelected marks the selected lot as one to sell together with the others that are marked, or
// takes that back, and selects the next lot, so that several in a row are marked by pressing the key
// as often. An order sells one stock, so a lot of another than those marked is refused.
func (m *HoldingsModel) markSelected() {
	i := m.table.Cursor()
	if i < 0 || i >= len(m.lots) {
		return
	}

	lot := m.lots[i]
	if marked := m.markedLots(); !m.marked[lot.ID] && len(marked) > 0 && marked[0].Symbol != lot.Symbol {
		m.markErr = fmt.Errorf("an order sells one stock, and the marked lots are %s", marked[0].Symbol)
		return
	}

	if m.marked[lot.ID] {
		delete(m.marked, lot.ID)
	} else {
		m.marked[lot.ID] = true
	}

	m.table.MoveDown(1)
	m.renderRows()
}

// markedLots returns the lots on display that are marked, in the order of the table.
func (m *HoldingsModel) markedLots() []portfolio.Lot {
	var lots []portfolio.Lot
	for _, lot := range m.lots {
		if m.marked[lot.ID] {
			lots = append(lots, lot)
		}
	}

	return lots
}

// editSelected opens the dialog on the selected lot, with the spec of that lot in its field. What
// the spec says once it is confirmed replaces the lot: it keeps its ID, and its day if the spec no
// longer has one. Without a lot to select, there is nothing to edit.
func (m *HoldingsModel) editSelected() (tea.Model, tea.Cmd) {
	i := m.table.Cursor()
	if i < 0 || i >= len(m.lots) {
		return m, nil
	}

	lot := m.lots[i]
	submit := func(spec string) (tea.Msg, error) {
		edited, err := portfolio.NewLot(spec)
		if err != nil {
			return nil, err
		}

		edited.ID = lot.ID
		if edited.Acquired.IsZero() {
			edited.Acquired = lot.Acquired
		}

		return SaveLotMsg{lot: edited}, nil
	}

	m.input = NewInputDialog("Edit lot", lotPlaceholder, submit, dialogWidth, m.style)
	m.input.SetValue(lot.String())

	return m, m.input.Init()
}

// openSale opens the form that records a sale of shares of the marked lots, in one order, or of the
// selected lot if none is marked: how many of each, at what price, on which day, which is today
// unless it is changed, the number of the order, and notes. Without a lot to select, there is nothing
// to sell.
func (m *HoldingsModel) openSale() (tea.Model, tea.Cmd) {
	lots := m.markedLots()
	if i := m.table.Cursor(); len(lots) == 0 && i >= 0 && i < len(m.lots) {
		lots = m.lots[i : i+1]
	}
	if len(lots) == 0 {
		return m, nil
	}

	// The marks were of one stock when they were made, but a lot can be edited after that.
	if symbols := heldSymbols(lots); len(symbols) > 1 {
		m.markErr = fmt.Errorf("an order sells one stock, and the marked lots are %s", strings.Join(symbols, " and "))
		return m, nil
	}

	// The placeholders are what is most likely typed: all that is left, at the price of today.
	price := "410.20"
	if quote, ok := m.portfolio.Quotes[lots[0].Symbol]; ok {
		price = quote.Price.StringFixed(2)
	}

	title := fmt.Sprintf("Sell %s of %s", lots[0].Symbol, lots[0].Acquired.Format(time.DateOnly))
	fields := []FormField{{Label: "Shares", Placeholder: lots[0].Remaining().String()}}
	if len(lots) > 1 {
		title = fmt.Sprintf("Sell %s of %s", lots[0].Symbol, count(len(lots), "lot"))
		fields = nil
		for _, lot := range lots {
			// An order usually sells all of most of its lots, so that is what the fields start with.
			label := strings.TrimSpace(lot.Acquired.Format(time.DateOnly) + " " + lot.Grant)
			fields = append(fields, FormField{
				Label:       ansi.Truncate(label, orderLotLabelWidth, "…"),
				Placeholder: "none",
				Value:       lot.Remaining().String(),
			})
		}
	}

	today := portfolio.DayOf(m.now())
	fields = append(fields,
		FormField{Label: "Price", Placeholder: price},
		FormField{Label: "Date", Value: today.Format(time.DateOnly)},
		FormField{Label: "Order", Placeholder: "number at the broker"},
		FormField{Label: "Notes", Lines: saleNoteLines},
	)
	m.form = NewFormDialog(title, fields, newSales(lots, m.portfolio.Sales, today), saleFormWidth, m.style)
	m.formLots = lots
	m.updateOrderTotal()

	return m, m.form.Init()
}

// updateOrderTotal sets what the shares typed into the open form of several lots come to, at the
// price typed, under its fields: the two numbers to compare with the order at the broker. As long as
// a field does not hold a number yet, it says nothing.
func (m *HoldingsModel) updateOrderTotal() {
	if m.form == nil || len(m.formLots) < 2 {
		return
	}

	values := m.form.Values()
	var shares decimal.Decimal
	for _, value := range values[:len(m.formLots)] {
		n, err := parseOrderShares(strings.TrimSpace(value))
		if err != nil {
			m.form.SetBody("")
			return
		}
		shares = shares.Add(n)
	}

	total := shares.String() + " " + m.formLots[0].Symbol
	if price, err := parsePrice(strings.TrimSpace(values[len(m.formLots)])); err == nil {
		total += " for " + portfolio.FormatUSD(shares.Mul(price))
	}
	m.form.SetBody(total)
}

// newSales returns what the sale form of lots does with its values, which are the shares of each of
// them, and then the price, the day, the number of the order and the notes. It turns them into the
// message that asks for a sale of each lot to be saved, on today's day if the form has none. Of
// several lots, one without shares is left out, and if more than one is not, the order needs the
// number that groups its sales. existing are the sales there are already, which may be of the same
// order. The form refuses what the store would, so that it can say so while it is still open.
func newSales(lots []portfolio.Lot, existing []portfolio.Sale, today time.Time) func(values []string) (tea.Msg, error) {
	return func(values []string) (tea.Msg, error) {
		var sales []portfolio.Sale
		var sold []portfolio.Lot // the lot of each of the sales
		for i, lot := range lots {
			shares, err := lotShares(lot, values[i], len(lots) > 1)
			if err != nil {
				return nil, err
			}
			if shares.IsPositive() {
				sales = append(sales, portfolio.Sale{LotID: lot.ID, Shares: shares})
				sold = append(sold, lot)
			}
		}
		if len(sales) == 0 {
			return nil, errors.New("a sale must have more than 0 shares")
		}

		rest := values[len(lots):]
		price, err := parsePrice(rest[0])
		if err != nil {
			return nil, err
		}

		date := today
		if rest[1] != "" {
			date, err = portfolio.ParseDay(rest[1])
			if err != nil {
				return nil, err
			}
		}

		number := rest[2]
		if len(sales) > 1 && number == "" {
			return nil, errors.New("the order needs a number to keep its lots together")
		}

		for i, lot := range sold {
			if date.Before(lot.Acquired) {
				return nil, fmt.Errorf("the lot was only acquired on %s", lot.Acquired.Format(time.DateOnly))
			}

			sales[i].Date, sales[i].Price, sales[i].Order, sales[i].Note = date, price, number, rest[3]
		}

		// All lots of the form are of one stock, so one of them stands for the order.
		first := portfolio.Sale{Symbol: sold[0].Symbol, Date: date}
		if err := validateOrder(existing, number, []portfolio.Sale{first}); err != nil {
			return nil, err
		}

		return SaveSalesMsg{sales: sales}, nil
	}
}

// lotShares reads how many shares of lot were sold, which is no more than it has left. In an order
// of several lots there may be none of one of them, and an error says which lot it is about.
func lotShares(lot portfolio.Lot, value string, several bool) (decimal.Decimal, error) {
	if !several {
		shares, err := decimal.NewFromString(value)
		switch {
		case err != nil:
			return shares, fmt.Errorf("%q is not a number of shares", value)
		case !shares.IsPositive():
			return shares, errors.New("a sale must have more than 0 shares")
		}

		return shares, checkLeft(lot, shares)
	}

	shares, err := parseOrderShares(value)
	if err == nil {
		err = checkLeft(lot, shares)
	}
	if err != nil {
		return shares, fmt.Errorf("%s: %w", lot.Acquired.Format(time.DateOnly), err)
	}

	return shares, nil
}

// parseOrderShares reads the shares of one of several lots, where an empty field is none.
func parseOrderShares(value string) (decimal.Decimal, error) {
	if value == "" {
		return decimal.Decimal{}, nil
	}

	shares, err := decimal.NewFromString(value)
	if err != nil || shares.IsNegative() {
		return decimal.Decimal{}, fmt.Errorf("%q is not a number of shares", value)
	}

	return shares, nil
}

// checkLeft refuses more shares than lot has left.
func checkLeft(lot portfolio.Lot, shares decimal.Decimal) error {
	if shares.GreaterThan(lot.Remaining()) {
		return fmt.Errorf("the lot has %s shares left, not %s", lot.Remaining(), shares)
	}

	return nil
}

// parsePrice reads what a share sold for, with or without the dollar sign in front of it.
func parsePrice(value string) (decimal.Decimal, error) {
	price, err := decimal.NewFromString(strings.TrimPrefix(value, "$"))
	if err != nil || !price.IsPositive() {
		return decimal.Decimal{}, fmt.Errorf("%q is not a price such as 410.20", value)
	}

	return price, nil
}

// saveSalesCmd returns a command that saves sales together and loads the portfolio again, in which
// the lots of the sales have that many shares fewer. Sales that were not saved leave the lots marked,
// for another try.
func (m *HoldingsModel) saveSalesCmd(sales []portfolio.Sale) tea.Cmd {
	store := m.store
	return func() tea.Msg {
		if err := store.SaveSales(sales); err != nil {
			return PortfolioLoadedMsg{err: err}
		}

		p, err := loadPortfolio(store)
		return PortfolioLoadedMsg{portfolio: p, err: err, sold: true}
	}
}

// askToDelete opens a dialog asking whether to delete the selected lot, which sends a DeleteLotMsg
// if the answer is yes. Without a lot to select, there is nothing to ask.
func (m *HoldingsModel) askToDelete() (tea.Model, tea.Cmd) {
	i := m.table.Cursor()
	if i < 0 || i >= len(m.lots) {
		return m, nil
	}

	lot := m.lots[i]
	question := fmt.Sprintf("Delete the %s %s of %s?", lot.Shares, lot.Symbol, lot.Acquired.Format(time.DateOnly))
	m.confirm = NewConfirmDialog("Delete lot", question, DeleteLotMsg{id: lot.ID}, m.style)

	return m, nil
}

// deleteLotCmd returns a command that deletes the lot with the given ID and loads the portfolio
// again, which then no longer has it.
func (m *HoldingsModel) deleteLotCmd(id int) tea.Cmd {
	store := m.store
	return func() tea.Msg {
		if err := store.DeleteLot(id); err != nil {
			return PortfolioLoadedMsg{err: err}
		}

		return loadPortfolioCmd(store)()
	}
}

// newLot turns the spec typed into the dialog into the message that asks for the lot to be saved. A
// lot whose spec has no day is of today.
func (m *HoldingsModel) newLot(spec string) (tea.Msg, error) {
	lot, err := portfolio.NewLot(spec)
	if err != nil {
		return nil, err
	}

	if lot.Acquired.IsZero() {
		lot.Acquired = portfolio.DayOf(m.now())
	}

	return SaveLotMsg{lot: lot}, nil
}

// saveLotCmd returns a command that saves lot and loads the portfolio again, which then has it.
func (m *HoldingsModel) saveLotCmd(lot portfolio.Lot) tea.Cmd {
	store := m.store
	return func() tea.Msg {
		if err := store.SaveLot(lot); err != nil {
			return PortfolioLoadedMsg{err: err}
		}

		return loadPortfolioCmd(store)()
	}
}

// updateRows fills the table with a row for every lot of the portfolio that has shares left. A lot
// that was sold to the last share is no holding any more, and is found among the sales.
func (m *HoldingsModel) updateRows() {
	m.lots = nil
	for _, lot := range m.portfolio.Lots {
		if lot.Remaining().IsPositive() {
			m.lots = append(m.lots, lot)
		}
	}

	m.renderRows()
}

// renderRows gives the table a row for every lot on display, with the gains in color if the account
// wants them, except on the selected row: the selection has a background of its own, which green or
// red is hard to read on, so the gain there is in the selection's color like the rest of the row. The
// row of a marked lot is bold and in a color of its own, and for the same reason only bold if it is
// selected.
func (m *HoldingsModel) renderRows() {
	// The row that is selected once the table has the rows, which is where setRows leaves it.
	selected := max(min(m.table.Cursor(), len(m.lots)-1), 0)

	rows := make([]table.Row, len(m.lots))
	for i, lot := range m.lots {
		quote := m.portfolio.Quotes[lot.Symbol]
		row := lotRow(lot, quote)
		colored := m.portfolio.ColorGains && i != selected
		if colored {
			row[gainColumn] = colorGain(row[gainColumn], lot, quote, m.style)
		}
		if m.marked[lot.ID] {
			for j, cell := range row {
				style := m.style.Marked
				if i == selected || j == gainColumn && colored {
					style = lipgloss.NewStyle()
				}
				row[j] = markCell(cell, style)
			}
		}
		rows[i] = shown(m, row)
	}

	setRows(&m.table, rows)
}

// View implements tea.Model by rendering the header above the table of lots, and the keys below it.
func (m *HoldingsModel) View() tea.View {
	header := m.headerView()
	box := m.style.Table.Render(m.table.View())
	frame := header + "\n" + box + "\n" + m.helpView()

	layers := []*lipgloss.Layer{lipgloss.NewLayer(frame)}
	if flyout := m.flyoutLayer(lipgloss.Height(box)); flyout != nil {
		// The flyout takes the right of the table's box, from its top to its bottom, and leaves the
		// left of every row in sight, which is what says whose details these are.
		flyout.X(lipgloss.Width(box) - flyout.Width())
		flyout.Y(lipgloss.Height(header))
		layers = append(layers, flyout)
	}
	if dialog := m.dialogLayer(lipgloss.Height(frame)); dialog != nil {
		// The dialog floats centered in front of everything else.
		dialog.X((lipgloss.Width(frame) - dialog.Width()) / 2)
		dialog.Y((lipgloss.Height(frame) - dialog.Height()) / 2)
		layers = append(layers, dialog)
	}

	c := lipgloss.NewCompositor(layers...)
	return tea.NewView(trimTrailingSpace(c.Render()) + "\n")
}

// flyoutLayer renders the details of the selected lot as a flyout of the given height, or returns
// nil if the flyout is closed or there is no lot to select. It is rendered from the selection every
// time, so it shows another lot as soon as another row is selected.
func (m *HoldingsModel) flyoutLayer(height int) *lipgloss.Layer {
	i := m.table.Cursor()
	if !m.details || i < 0 || i >= len(m.lots) {
		return nil
	}

	// Without the colors of the gains, the gain in the details is in the color of its label, as it
	// is in the table.
	style := m.style
	if !m.portfolio.ColorGains {
		style.Gain, style.Loss = lipgloss.NewStyle(), lipgloss.NewStyle()
	}

	lot := m.lots[i]
	return lotDetails(lot, m.portfolio.Quotes[lot.Symbol], m.portfolio.GainsTaxRate, style).Layer(flyoutWidth, height, m.style)
}

// dialogLayer renders whichever dialog is open, or returns nil if none is. Only the form of an order
// of many lots can need more than height lines, which are all there are, and is kept to them.
func (m *HoldingsModel) dialogLayer(height int) *lipgloss.Layer {
	switch {
	case m.input != nil:
		return m.input.Layer()
	case m.confirm != nil:
		return m.confirm.Layer()
	case m.form != nil:
		m.form.SetMaxHeight(height)
		return m.form.Layer()
	default:
		return nil
	}
}

// headerView renders the two lines above the table: the positions the lots add up to on the left,
// or only the marked ones while there are any, with the prices they are valued at underneath, and the
// account values on the right. If the last
// load failed, why it did stands where the prices otherwise are.
func (m *HoldingsModel) headerView() string {
	summary := positions(m.portfolio.Lots)
	if marked := m.markedLots(); len(marked) > 0 {
		summary = count(len(marked), "lot") + " marked · " + positions(marked)
	}

	err := m.err
	if m.markErr != nil {
		err = m.markErr
	}

	return portfolioHeader(summary, m.portfolio, err, m.width-cellPadding, m.style)
}

// helpView renders the keys worth knowing in two lines, as every view does: getting around on the
// first, and what can be done to the table on the second. While a dialog is open it shows the
// dialog's keys instead, since none of the others reach the view in that state anyway. Those take a
// single line, and the second is left empty so that the frame keeps its height.
func (m *HoldingsModel) helpView() string {
	help, nav := m.table.Help, m.table.KeyMap

	switch {
	case m.input != nil:
		return help.ShortHelpView([]key.Binding{
			key.NewBinding(key.WithKeys("enter"), key.WithHelp("enter", "save")),
			key.NewBinding(key.WithKeys("esc"), key.WithHelp("esc", "cancel")),
		}) + "\n"
	case m.confirm != nil:
		return help.ShortHelpView([]key.Binding{
			key.NewBinding(key.WithKeys("y"), key.WithHelp("y", "delete")),
			key.NewBinding(key.WithKeys("n"), key.WithHelp("n", "cancel")),
		}) + "\n"
	case m.form != nil:
		// In the notes enter starts a new line, so there it is ctrl+s that saves.
		save := key.NewBinding(key.WithKeys("enter"), key.WithHelp("enter", "save"))
		if m.form.OnMultiline() {
			save = key.NewBinding(key.WithKeys("ctrl+s"), key.WithHelp("ctrl+s", "save"))
		}

		return help.ShortHelpView([]key.Binding{
			save,
			key.NewBinding(key.WithKeys("tab"), key.WithHelp("tab", "next field")),
			key.NewBinding(key.WithKeys("esc"), key.WithHelp("esc", "cancel")),
		}) + "\n"
	}

	// The flyout is no dialog and leaves every key what it was, so all it changes is which key
	// is the one to know about it: the one that opens it, or the one that closes it.
	details := m.keys.Details
	if m.details {
		details = m.keys.Close
	}

	return help.ShortHelpView([]key.Binding{nav.LineUp, nav.LineDown, m.keys.Quit}) + "\n" +
		help.ShortHelpView([]key.Binding{m.keys.Add, m.keys.Edit, m.keys.Mark, m.keys.Sell, m.keys.Delete, details})
}

// positions sums up lots as how many shares of each stock are left of them, the stocks in alphabetical
// order, such as "3 AAPL · 10 PANW". It is what the Holdings view says above its table, where the
// rows only have the shares of one lot each.
func positions(lots []portfolio.Lot) string {
	shares := make(map[string]decimal.Decimal)
	for _, lot := range lots {
		if left := lot.Remaining(); left.IsPositive() {
			shares[lot.Symbol] = shares[lot.Symbol].Add(left)
		}
	}

	if len(shares) == 0 {
		return "No shares held"
	}

	var parts []string
	for _, symbol := range slices.Sorted(maps.Keys(shares)) {
		parts = append(parts, shares[symbol].String()+" "+symbol)
	}

	return strings.Join(parts, " · ")
}

// lotDetails is what the flyout says about a lot, valued at quote, which is the zero Quote if there
// is none of the lot's stock. It has what the row has no room for: the shares the lot was acquired
// with and how many of them were sold, where the row only has those that are left, and what those
// have gained since. What is not known is a dash, as it is in the row, and the gain is known only
// if both the cost and the price are. The value is in the gold of style, as the part of the total
// that it is, and the gain in its green or, if it is a loss, its red. Under the gain is the tax that
// selling the shares at that price would cost at gainsTaxRate, which the table has no column for.
// An account without that rate, where gainsTaxRate is not valid, has no such row.
func lotDetails(lot portfolio.Lot, quote portfolio.Quote, gainsTaxRate decimal.NullDecimal, style Style) Flyout {
	from := noValue
	if lot.Grant != "" {
		from = lot.Grant
	}

	cost, price, valueLeft := noValue, noValue, noValue
	if !lot.Cost.IsZero() {
		cost = portfolio.FormatUSD(lot.Cost)
	}
	if quote.Symbol != "" {
		price = portfolio.FormatUSD(quote.Price)
		valueLeft = portfolio.FormatUSD(lot.Remaining().Mul(quote.Price))
	}

	// Only a value that is known stands out. A dash in gold would be a number that is not there.
	var valueStyle lipgloss.Style
	if quote.Symbol != "" {
		valueStyle = style.Value
	}

	value := []FlyoutRow{
		{Label: "Cost per share", Value: cost},
		{Label: "Price per share", Value: price},
		{Label: "Value of what is left", Value: valueLeft, ValueStyle: valueStyle},
	}
	if !lot.Cost.IsZero() && quote.Symbol != "" {
		gainStyle := style.Gain
		if quote.Price.LessThan(lot.Cost) {
			gainStyle = style.Loss
		}

		// The percentage goes on a row of its own, so that the dollars of the gain end where the
		// dollars of the value above them do.
		dollars, percent := lotGain(lot, quote.Price)
		value = append(value,
			FlyoutRow{Label: "Gain", Value: dollars, ValueStyle: gainStyle},
			FlyoutRow{Value: percent, ValueStyle: gainStyle},
		)
	} else {
		value = append(value, FlyoutRow{Label: "Gain", Value: noValue})
	}

	if gainsTaxRate.Valid {
		value = append(value, FlyoutRow{Label: "Tax on the gain", Value: lotTax(lot, quote, gainsTaxRate.Decimal)})
	}

	return Flyout{
		Title: lot.Symbol + " of " + lot.Acquired.Format(time.DateOnly),
		Sections: []FlyoutSection{
			{Title: "Shares", Rows: []FlyoutRow{
				{Label: "From", Value: from},
				{Label: "Acquired", Value: lot.Shares.String()},
				{Label: "Sold", Value: lot.Sold.String()},
				{Label: "Left", Value: lot.Remaining().String()},
			}},
			{Title: "Value", Rows: value},
		},
	}
}

// lotGain renders what the shares that are left of lot have gained since they were acquired, at the
// given price of one of them: in dollars, such as "$64.52", and in percent of what they cost, such
// as "▲ 4.2%", or "-$5,019.25" and "▼ 42.7%" for a loss. The arrow carries the direction of the
// percentage, as it does for the change of a price in the header. The lot has to have a cost.
func lotGain(lot portfolio.Lot, price decimal.Decimal) (dollars, percent string) {
	gain, _ := lot.Gain(price)
	growth, _ := lot.GrowthPercent(price)

	arrow := "▲"
	if growth.IsNegative() {
		arrow = "▼"
	}

	return portfolio.FormatUSD(gain), arrow + " " + growth.Abs().StringFixed(1) + "%"
}

// lotTax renders the tax that selling the shares that are left of lot at quote would cost, at rate
// in percent, such as "$17.03". It is a dash if the gain is not known, for want of a cost or of a
// quote, which is then the zero Quote. A lot that lost is not taxed, which reads as "$0.00".
func lotTax(lot portfolio.Lot, quote portfolio.Quote, rate decimal.Decimal) string {
	gained, ok := lot.Gain(quote.Price)
	if !ok || quote.Symbol == "" {
		return noValue
	}

	return portfolio.FormatUSD(portfolio.GainsTax(gained, rate))
}

// lotRow renders a lot as a row of the Holdings table with all its columns: the grant it was
// released from, if any, the shares that are left of it, what one of them cost, if that is known,
// and what they are worth at quote, which is the zero Quote if there is none of the lot's stock.
// With both a cost and a quote, it says how far the price is from the cost. The value comes last,
// where the header's values end. The
// numbers are right-aligned for their digits to line up down the column. The table has no
// alignment of its own, so the values are padded out here.
func lotRow(lot portfolio.Lot, quote portfolio.Quote) table.Row {
	cost, price, gain, value := noValue, noValue, noValue, noValue
	if !lot.Cost.IsZero() {
		cost = portfolio.FormatUSD(lot.Cost)
	}
	if quote.Symbol != "" {
		price = portfolio.FormatUSD(quote.Price)
		value = portfolio.FormatUSD(lot.Remaining().Mul(quote.Price))
		if growth, ok := lot.GrowthPercent(quote.Price); ok {
			gain = formatGrowth(growth)
		}
	}

	return table.Row{
		lot.Acquired.Format(time.DateOnly),
		lot.Symbol,
		lot.Grant,
		fmt.Sprintf("%*s", sharesColumnWidth, lot.Remaining()),
		fmt.Sprintf("%*s", priceColumnWidth, cost),
		fmt.Sprintf("%*s", priceColumnWidth, price),
		fmt.Sprintf("%*s", gainColumnWidth, gain),
		fmt.Sprintf("%*s", valueColumnWidth, value),
	}
}

// colorGain renders cell, the gain of lot at quote as the table shows it, in the color of where
// the price went since the lot was acquired: style.Gain if up, style.Loss if down, and style.Flat if
// by less than the tenth of a percent the cell is rounded to, or by what is not known, for want of a
// cost or a quote, which is then the zero Quote.
//
// Only the foreground is set, and taken back to the terminal's own after the cell, rather than
// ending in the full reset lipgloss renders: that would also end any style the table wraps the row
// in, such as the selection's background, right after the cell. The selected row is not colored for
// now, but a cell should not decide what the rest of its row looks like.
func colorGain(cell string, lot portfolio.Lot, quote portfolio.Quote, style Style) string {
	color := style.Flat
	if growth, ok := lot.GrowthPercent(quote.Price); ok && quote.Symbol != "" {
		switch growth.Round(1).Sign() {
		case 1:
			color = style.Gain
		case -1:
			color = style.Loss
		}
	}

	return ansi.Style{}.ForegroundColor(color.GetForeground()).String() + cell +
		ansi.Style{}.ForegroundColor(nil).String()
}

// markCell renders a cell of a lot that is marked to be sold with others: in bold, and in the
// foreground of style if it has one. As in colorGain it takes back only what it set, so that the
// selection's background carries on behind the whole row.
func markCell(cell string, style lipgloss.Style) string {
	begin, end := ansi.Style{}.Bold(), ansi.Style{}.Normal()
	if color := style.GetForeground(); color != (lipgloss.NoColor{}) {
		begin, end = begin.ForegroundColor(color), end.ForegroundColor(nil)
	}

	return begin.String() + cell + end.String()
}

// formatGrowth renders a growth in percent to one decimal and with its sign, such as "+123.4%" or
// "-12.5%". The sign is there for a gain as well, so that the column reads as changes rather than
// as shares of something.
func formatGrowth(growth decimal.Decimal) string {
	// Rounded before the sign is read, so that next to nothing lost is not "-0.0%".
	growth = growth.Round(1)

	sign := "+"
	if growth.IsNegative() {
		sign = "-"
	}

	return sign + growth.Abs().StringFixed(1) + "%"
}
