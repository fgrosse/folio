package tui

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/table"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/shopspring/decimal"

	"github.com/fgrosse/folio/internal/portfolio"
)

const (
	// taxColumnWidth fits the tax on a sale up to $99,999.99 with the mark of a cleared sale in
	// front of it.
	taxColumnWidth = 12

	// saleDayColumnWidth fits a day with the mark of an order behind it, or that of one of its lots in
	// front of it.
	saleDayColumnWidth = dayColumnWidth + 2

	// saleAmountColumnWidth fits proceeds up to $9,999,999.99, and a gain with its sign up to
	// +$999,999.99. It is a column narrower than that of a value, which is the room for the marks.
	saleAmountColumnWidth = valueColumnWidth - 1

	// salesColumnsWidth is what the columns of the Sales table that are always there occupy, with
	// their padding. They are all of the narrowest window: the grant and the price of a share are
	// only in a window with room for them, which is what SalesModel.layout decides.
	salesColumnsWidth = saleDayColumnWidth + symbolColumnWidth + sharesColumnWidth + 2*saleAmountColumnWidth + taxColumnWidth +
		6*cellPadding

	// saleGrantMinWidth is the least room the column of the grant is worth having with.
	saleGrantMinWidth = 8

	// saleGrantColumn and salePriceColumn are where the grant and the price stand among all the
	// columns, for leaving them out.
	saleGrantColumn = 2
	salePriceColumn = 4

	// clearedMark stands in front of the tax on a sale that is cleared.
	clearedMark = "✓"

	// collapsedMark and expandedMark stand behind the day of an order of several lots, and say
	// whether the lots have rows of their own under it. lotMark and lastLotMark stand in front of
	// those, where the day is the one the lot was acquired on.
	collapsedMark = "▸"
	expandedMark  = "▾"
	lotMark       = "├"
	lastLotMark   = "└"
)

// A SalesModel is the Sales view: every sale, with what it brought in and gained. Together they are
// the part of the account that has been turned into money. Sales of several lots in one order are one
// row, as they are at the broker, which expands into a row for each of the lots.
type SalesModel struct {
	store     Store
	style     Style
	keys      keyMap
	table     table.Model
	width     int             // width of the table, which the header line is spread across
	height    int             // height of the view, which an open dialog has to fit into
	showGrant bool            // the window has room for the column of the grant
	showPrice bool            // the window has room for the column of the price as well
	portfolio Portfolio       // the account as it was last loaded
	rows      []salesTableRow // what each row of the table stands for
	expanded  map[string]bool // the numbers of the orders whose lots have rows of their own
	err       error           // why the last load failed or had no fresh quotes, nil unless it did
	confirm   *ConfirmDialog  // the dialog asking whether to delete or clear sales, nil unless it is open
	confirms  string          // what a yes to that dialog does, in a word for the help
	plan      *FormDialog     // the form that plans a sale, nil unless it is open
	order     *FormDialog     // the form that sets the order of sales, nil unless it is open
}

// A salesTableRow is what one row of the Sales table stands for: an order, or one of its sales under
// it once it is expanded. An order of a single sale is that sale.
type salesTableRow struct {
	order portfolio.Order
	sale  int // the index of the sale in the order, or -1 for the whole order
}

// sales are the sales the row stands for, which are what the keys of the view act on.
func (r salesTableRow) sales() []portfolio.Sale {
	if r.sale < 0 {
		return r.order.Sales
	}

	return r.order.Sales[r.sale : r.sale+1]
}

// cleared is whether the tax on all that the row stands for is settled.
func (r salesTableRow) cleared() bool {
	return portfolio.Order{Sales: r.sales()}.Cleared()
}

// saleIDs returns the IDs of sales, by which the store knows them.
func saleIDs(sales []portfolio.Sale) []int {
	ids := make([]int, len(sales))
	for i, sale := range sales {
		ids[i] = sale.ID
	}

	return ids
}

// ClearSalesMsg reports that the user confirmed marking the sales with the given IDs as cleared.
type ClearSalesMsg struct {
	ids []int
}

// SetOrderMsg reports that the form was confirmed with the number of the order that the sales with the
// given IDs were sold in, which is empty if they are to be in none.
type SetOrderMsg struct {
	ids    []int
	number string
}

// DeleteSalesMsg reports that the user confirmed deleting the sales with the given IDs.
type DeleteSalesMsg struct {
	ids []int
}

// NewSalesModel returns the Sales view over store, rendered in style.
func NewSalesModel(store Store, style Style) *SalesModel {
	m := &SalesModel{
		store: store,
		style: style,
		keys:  defaultKeyMap(),

		expanded: make(map[string]bool),
		// A real width arrives with the first WindowSizeMsg, as it does for the other views.
		width: minTableWidth,
	}
	m.table = newTable(style, m.columns())

	return m
}

// layout decides which columns the table has room for at its width and sets it up with those, and
// with the rows to match. The tax on a sale is always among them, since what is owed is what the
// view keeps track of. The grant comes first of the two that are not: no other column says where
// the shares were from, while the price of one is the proceeds over the shares.
func (m *SalesModel) layout() {
	room := m.width - salesColumnsWidth - cellPadding
	m.showGrant = room >= saleGrantMinWidth
	m.showPrice = room-priceColumnWidth-cellPadding >= saleGrantMinWidth

	// The table renders every row with the columns it has, so the rows go before the columns
	// change in number and come back after.
	cursor := m.table.Cursor()
	m.table.SetRows(nil)
	m.table.SetColumns(m.columns())
	m.updateRows()
	m.table.SetCursor(cursor)
}

// shownSale returns those of cells, which are one for every column of the table, whose columns the
// window has room for. It is what keeps the columns and the cells of a row the same in number.
func shownSale[T any](m *SalesModel, cells []T) []T {
	cells = slices.Clone(cells)

	// The price is the later of the two, so that leaving it out does not move the grant.
	if !m.showPrice {
		cells = slices.Delete(cells, salePriceColumn, salePriceColumn+1)
	}
	if !m.showGrant {
		cells = slices.Delete(cells, saleGrantColumn, saleGrantColumn+1)
	}

	return cells
}

// columns returns the table's columns, the column of the grant taking whatever the width leaves,
// if it is there. The titles of the number columns are padded like the numbers under them, so that
// they end where the numbers do.
func (m *SalesModel) columns() []table.Column {
	grantWidth := m.width - salesColumnsWidth - cellPadding
	if m.showPrice {
		grantWidth -= priceColumnWidth + cellPadding
	}

	// Without the grant, the symbol takes the little that the width leaves, so that the last
	// column still ends where the table does.
	symbolWidth := symbolColumnWidth
	if !m.showGrant {
		symbolWidth = m.width - salesColumnsWidth + symbolColumnWidth
	}

	return shownSale(m, []table.Column{
		{Title: "Sold on", Width: saleDayColumnWidth},
		{Title: "Symbol", Width: symbolWidth},
		{Title: "From", Width: grantWidth},
		{Title: fmt.Sprintf("%*s", sharesColumnWidth, "Shares"), Width: sharesColumnWidth},
		{Title: fmt.Sprintf("%*s", priceColumnWidth, "Price"), Width: priceColumnWidth},
		{Title: fmt.Sprintf("%*s", saleAmountColumnWidth, "Proceeds"), Width: saleAmountColumnWidth},
		{Title: fmt.Sprintf("%*s", taxColumnWidth, "Tax"), Width: taxColumnWidth},
		{Title: fmt.Sprintf("%*s", saleAmountColumnWidth, "Gain"), Width: saleAmountColumnWidth},
	})
}

// Title implements ViewModel by naming the view in the app's tab bar.
func (m *SalesModel) Title() string {
	return "Sales"
}

// CapturesKeys implements KeyCapturer: while the question is open the keyboard belongs to it, down
// to the keys that would otherwise switch views.
func (m *SalesModel) CapturesKeys() bool {
	return m.confirm != nil || m.plan != nil || m.order != nil
}

// Init implements tea.Model by loading the portfolio.
func (m *SalesModel) Init() tea.Cmd {
	return loadPortfolioCmd(m.store)
}

// Update implements tea.Model by fitting the table to the window, filling it with the sales of the
// portfolio once it is loaded, and moving the selection through it.
func (m *SalesModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.KeyPressMsg:
		return m.handleKeyPress(msg)
	case tea.WindowSizeMsg:
		m.width = tableWidth(msg.Width)
		m.layout()
		m.table.SetWidth(m.width)
		m.table.SetHeight(msg.Height - chromeHeight)
		m.height = msg.Height
		m.updatePlan()
		return m, nil
	case PortfolioLoadedMsg:
		m.err = msg.err
		if msg.err == nil {
			// Quotes that could not be refreshed do not make the portfolio any less the latest.
			m.err = msg.quotesErr
			m.portfolio = msg.portfolio
			m.updateRows()
			m.updatePlan()
		}
		return m, nil
	case DeleteSalesMsg:
		m.confirm = nil
		return m, m.deleteSalesCmd(msg.ids)
	case ClearSalesMsg:
		m.confirm = nil
		return m, m.clearSalesCmd(msg.ids, true)
	case ConfirmCanceledMsg:
		m.confirm = nil
		return m, nil
	case SetOrderMsg:
		m.order = nil
		return m, m.setOrderCmd(msg.ids, msg.number)
	case FormCanceledMsg:
		m.plan, m.order = nil, nil
		return m, nil
	}

	// The ticks that blink the cursor of a field of the plan are messages like any other, and so is
	// what is pasted into one, which the plan follows as it does what is typed.
	if m.plan != nil {
		cmd := m.plan.Update(msg)
		m.updatePlan()
		return m, cmd
	}
	if m.order != nil {
		return m, m.order.Update(msg)
	}

	return m, nil
}

// handleKeyPress does what each key of the view stands for to the selected sale or order, and hands
// every other key to the table, which moves the selection. While a question or a form is open, every
// key is its own.
func (m *SalesModel) handleKeyPress(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	if m.confirm != nil {
		return m, m.confirm.HandleKeyPress(msg)
	}

	if m.plan != nil {
		cmd := m.plan.HandleKeyPress(msg)
		m.updatePlan()
		return m, cmd
	}
	if m.order != nil {
		return m, m.order.HandleKeyPress(msg)
	}

	switch {
	case key.Matches(msg, m.keys.Quit):
		return m, tea.Quit
	case key.Matches(msg, m.keys.Add):
		return m.openPlan()
	case key.Matches(msg, m.keys.Delete):
		return m.askToDelete()
	case key.Matches(msg, m.keys.Clear):
		return m.toggleCleared()
	case key.Matches(msg, m.keys.ClearYear):
		return m.askToClearYear()
	case key.Matches(msg, m.keys.Order):
		return m.openOrder()
	case key.Matches(msg, m.keys.Details):
		m.toggleExpanded()
		return m, nil
	}

	var cmd tea.Cmd
	m.table, cmd = m.table.Update(msg)
	return m, cmd
}

// selectedRow returns what the row the selection is on stands for, if there is one.
func (m *SalesModel) selectedRow() (salesTableRow, bool) {
	i := m.table.Cursor()
	if i < 0 || i >= len(m.rows) {
		return salesTableRow{}, false
	}

	return m.rows[i], true
}

// selected returns the sale the selection is on, or the first of the order it is on, if there is one.
func (m *SalesModel) selected() (portfolio.Sale, bool) {
	row, ok := m.selectedRow()
	if !ok {
		return portfolio.Sale{}, false
	}

	return row.sales()[0], true
}

// toggleExpanded gives each lot of the selected order a row under it, or takes those rows away again.
// It does the latter from any of them too, and leaves the order selected. An order of one lot has
// nothing to expand into.
func (m *SalesModel) toggleExpanded() {
	row, ok := m.selectedRow()
	if !ok || len(row.order.Sales) < 2 {
		return
	}

	// The lots are right under their order, so the order is as many rows up as the lot is down.
	cursor := m.table.Cursor() - (row.sale + 1)
	m.expanded[row.order.Number] = !m.expanded[row.order.Number]
	m.updateRows()
	m.table.SetCursor(cursor)
}

// askToDelete opens a dialog asking whether to delete the selected sale, or all sales of the selected
// order, which sends a DeleteSalesMsg if the answer is yes. Before anything was sold, there is
// nothing to ask.
func (m *SalesModel) askToDelete() (tea.Model, tea.Cmd) {
	row, ok := m.selectedRow()
	if !ok {
		return m, nil
	}

	selected := portfolio.Order{Number: row.order.Number, Sales: row.sales()}
	first := selected.Sales[0]
	sold := fmt.Sprintf("%s %s on %s", selected.Shares(), first.Symbol, first.Date.Format(time.DateOnly))
	title, question := "Delete sale", "Delete the sale of "+sold+"?"
	if row.sale < 0 {
		title = "Delete order"
		question = fmt.Sprintf("Delete order %s of %s, all %s of it?", selected.Number, sold, count(len(selected.Sales), "sale"))
	}

	m.confirm = NewConfirmDialog(title, question, DeleteSalesMsg{ids: saleIDs(selected.Sales)}, m.style)
	m.confirms = "delete"

	return m, nil
}

// askToClearYear opens a dialog asking whether to clear every sale of the year of the selected one
// that is not cleared yet, which sends a ClearSalesMsg if the answer is yes. A tax return settles
// the sales of one year, so that is what is cleared in one go, and the later sales stay owed. The
// question says what tax goes with them if the account has a rate to work it out with. In a year
// with nothing left to clear there is nothing to ask.
func (m *SalesModel) askToClearYear() (tea.Model, tea.Cmd) {
	selected, ok := m.selected()
	if !ok {
		return m, nil
	}

	year := selected.Date.Year()
	var open []portfolio.Sale
	for _, sale := range m.portfolio.Sales {
		if sale.Date.Year() == year && !sale.Cleared {
			open = append(open, sale)
		}
	}
	if len(open) == 0 {
		return m, nil
	}

	question := fmt.Sprintf("Mark %s of %d as cleared", count(len(open), "sale"), year)
	if rate := m.portfolio.GainsTaxRate; rate.Valid {
		question += ", with " + portfolio.FormatUSD(portfolio.TaxOwed(open, rate.Decimal)) + " of tax"
	}

	m.confirm = NewConfirmDialog("Clear tax year", question+"?", ClearSalesMsg{ids: saleIDs(open)}, m.style)
	m.confirms = "clear"

	return m, nil
}

// toggleCleared marks the selected sale, or every sale of the selected order, as cleared, or as not
// cleared if all of it is: the tax on it is settled with the tax office, or still owed. It does not
// ask first, since the same key takes it back.
func (m *SalesModel) toggleCleared() (tea.Model, tea.Cmd) {
	row, ok := m.selectedRow()
	if !ok {
		return m, nil
	}

	return m, m.clearSalesCmd(saleIDs(row.sales()), !row.cleared())
}

// orderFormWidth is how many columns the field for the number of an order takes.
const orderFormWidth = 24

// openOrder opens the form that sets which order the selected sale was sold in, or renames the
// selected order. Sales that were recorded one by one become an order by being given the same
// number, so a sale without one is offered that of an order of its stock on its day, if there is
// any. Before anything was sold, there is nothing to set.
func (m *SalesModel) openOrder() (tea.Model, tea.Cmd) {
	row, ok := m.selectedRow()
	if !ok {
		return m, nil
	}

	selected := portfolio.Order{Number: row.order.Number, Sales: row.sales()}
	first := selected.Sales[0]
	number := selected.Number
	for _, sale := range m.portfolio.Sales {
		if number == "" && sale.Symbol == first.Symbol && sale.Date.Equal(first.Date) {
			number = sale.Order
		}
	}

	ids := saleIDs(selected.Sales)
	submit := func(values []string) (tea.Msg, error) {
		if err := validateOrder(m.portfolio.Sales, values[0], selected.Sales); err != nil {
			return nil, err
		}

		return SetOrderMsg{ids: ids, number: values[0]}, nil
	}

	title := fmt.Sprintf("Order of %s %s sold on %s", selected.Shares(), first.Symbol, first.Date.Format(time.DateOnly))
	fields := []FormField{{Label: "Number", Value: number}}
	m.order = NewFormDialog(title, fields, submit, orderFormWidth, m.style)

	return m, m.order.Init()
}

// validateOrder says what keeps sales from joining those of existing that have the number of their
// order, as the store does, for a form to say it while it is still open. Without a number they join
// none.
func validateOrder(existing []portfolio.Sale, number string, sales []portfolio.Sale) error {
	if number == "" {
		return nil
	}

	order := portfolio.Order{Number: number}
	for _, sale := range existing {
		if sale.Order == number {
			order.Sales = append(order.Sales, sale)
		}
	}
	order.Sales = append(order.Sales, sales...)

	return order.Validate()
}

// setOrderCmd returns a command that sets the order of the sales with the given IDs and loads the
// portfolio again, in which they are one.
func (m *SalesModel) setOrderCmd(ids []int, number string) tea.Cmd {
	store := m.store
	return func() tea.Msg {
		if err := store.SetOrder(ids, number); err != nil {
			return PortfolioLoadedMsg{err: err}
		}

		return loadPortfolioCmd(store)()
	}
}

// clearSalesCmd returns a command that marks the sales with the given IDs as cleared, or as not
// cleared, and loads the portfolio again, in which their tax is no longer owed, or is again.
func (m *SalesModel) clearSalesCmd(ids []int, cleared bool) tea.Cmd {
	store := m.store
	return func() tea.Msg {
		if err := store.ClearSales(ids, cleared); err != nil {
			return PortfolioLoadedMsg{err: err}
		}

		return loadPortfolioCmd(store)()
	}
}

// deleteSalesCmd returns a command that deletes the sales with the given IDs and loads the portfolio
// again, in which the shares of the sales are their lots' again.
func (m *SalesModel) deleteSalesCmd(ids []int) tea.Cmd {
	store := m.store
	return func() tea.Msg {
		if err := store.DeleteSales(ids); err != nil {
			return PortfolioLoadedMsg{err: err}
		}

		return loadPortfolioCmd(store)()
	}
}

// updateRows fills the table with a row for every order of the portfolio, and one for each lot of
// those that are expanded.
func (m *SalesModel) updateRows() {
	rate := m.portfolio.GainsTaxRate
	m.rows = nil
	var rows []table.Row
	add := func(row salesTableRow, cells table.Row) {
		m.rows = append(m.rows, row)
		rows = append(rows, shownSale(m, cells))
	}

	for _, order := range portfolio.Orders(m.portfolio.Sales) {
		if len(order.Sales) == 1 {
			add(salesTableRow{order: order}, saleRow(order.Sales[0], rate))
			continue
		}

		expanded := m.expanded[order.Number]
		add(salesTableRow{order: order, sale: -1}, orderRow(order, rate, expanded))
		if !expanded {
			continue
		}

		for i, sale := range order.Sales {
			add(salesTableRow{order: order, sale: i}, orderLotRow(sale, rate, i == len(order.Sales)-1))
		}
	}

	setRows(&m.table, rows)
}

// View implements tea.Model by rendering the header above the table of sales, and the keys below it.
func (m *SalesModel) View() tea.View {
	frame := m.headerView() + "\n" +
		m.style.Table.Render(m.table.View()) + "\n" +
		m.helpView()

	layers := []*lipgloss.Layer{lipgloss.NewLayer(frame)}
	var dialog *lipgloss.Layer
	switch {
	case m.confirm != nil:
		dialog = m.confirm.Layer()
	case m.plan != nil:
		dialog = m.plan.Layer()
	case m.order != nil:
		dialog = m.order.Layer()
	}
	if dialog != nil {
		// The dialog floats centered in front of the table, as those of the other views do.
		dialog.X(max(0, (lipgloss.Width(frame)-dialog.Width())/2))
		dialog.Y(max(0, (lipgloss.Height(frame)-dialog.Height())/2))
		layers = append(layers, dialog)
	}

	c := lipgloss.NewCompositor(layers...)
	return tea.NewView(trimTrailingSpace(c.Render()) + "\n")
}

// headerView renders the two lines above the table: what the sales have realized and what tax is
// still owed on it on the left, and the account values on the right. Under the
// summary is what the table has no column for of the selected sale or order, or the prices if there
// is no such thing.
func (m *SalesModel) headerView() string {
	var note string
	if row, ok := m.selectedRow(); ok {
		note = saleNote(row)
	}

	return notedHeader(realizedSummary(m.portfolio.Sales, m.portfolio.GainsTaxRate), note, m.portfolio, m.err, m.width-cellPadding, m.style)
}

// saleNote says on one line what the table has no column for of the sale or the order in row: the
// number of the order, which the table cuts short where it has no room, how many lots it sold from,
// and the note, all of its lines on that one. The sales of an order that was entered as one have the
// same note, which is said once.
func saleNote(row salesTableRow) string {
	var parts []string
	if row.order.Number != "" {
		parts = append(parts, "Order "+row.order.Number)
	}
	if row.sale < 0 {
		parts = append(parts, count(len(row.order.Sales), "lot"))
	}

	var notes []string
	for _, sale := range row.sales() {
		if sale.Note != "" && !slices.Contains(notes, sale.Note) {
			notes = append(notes, sale.Note)
		}
	}
	for _, note := range notes {
		parts = append(parts, strings.Join(strings.Fields(strings.ReplaceAll(note, "\n", " · ")), " "))
	}

	return strings.Join(parts, " · ")
}

// helpView renders the keys worth knowing in two lines, as every view does: getting around on the
// first, and planning a sale and what can be done to the selected one on the second. While the
// question or the plan is open it shows the keys that work there instead, on one line, and leaves
// the second empty so that the frame keeps its height.
func (m *SalesModel) helpView() string {
	help, nav := m.table.Help, m.table.KeyMap

	if m.confirm != nil {
		return help.ShortHelpView([]key.Binding{
			key.NewBinding(key.WithKeys("y"), key.WithHelp("y", m.confirms)),
			key.NewBinding(key.WithKeys("n"), key.WithHelp("n", "cancel")),
		}) + "\n"
	}

	if m.plan != nil {
		return help.ShortHelpView([]key.Binding{
			key.NewBinding(key.WithKeys("tab"), key.WithHelp("tab", "next field")),
			m.keys.Close,
		}) + "\n"
	}

	if m.order != nil {
		return help.ShortHelpView([]key.Binding{
			key.NewBinding(key.WithKeys("enter"), key.WithHelp("enter", "save")),
			key.NewBinding(key.WithKeys("esc"), key.WithHelp("esc", "cancel")),
		}) + "\n"
	}

	plan := m.keys.Add
	plan.SetHelp(plan.Help().Key, "plan sale")

	// The key that clears a sale takes that back on one that is cleared, and says so.
	toggle := m.keys.Clear
	if row, ok := m.selectedRow(); ok && row.cleared() {
		toggle.SetHelp(toggle.Help().Key, "unclear tax")
	}

	// Only an order of several lots has any to show, so only there is the key worth knowing.
	first := []key.Binding{nav.LineUp, nav.LineDown}
	if row, ok := m.selectedRow(); ok && len(row.order.Sales) > 1 {
		lots := m.keys.Details
		lots.SetHelp(lots.Help().Key, "show lots")
		if m.expanded[row.order.Number] {
			lots.SetHelp(lots.Help().Key, "hide lots")
		}
		first = append(first, lots)
	}

	return help.ShortHelpView(append(first, m.keys.Quit)) + "\n" +
		help.ShortHelpView([]key.Binding{plan, m.keys.Order, m.keys.Delete, toggle, m.keys.ClearYear})
}

// realizedSummary sums up sales as the money they brought in, the gain in it and the tax that is
// still owed on it at rate, such as "Realized $20,510.00 · gain +$12,385.00 · tax owed $3,269.64".
// It is what the Sales view says above its table. The gain is that of the sales whose cost is
// known, and the summary says how many it leaves out. What is owed is the tax on the sales that are
// not cleared, and is left unsaid where there is nothing to work it out from: no rate, which is not
// valid then, or no gain that is known.
func realizedSummary(sales []portfolio.Sale, rate decimal.NullDecimal) string {
	if len(sales) == 0 {
		return "Nothing sold yet"
	}

	realized := portfolio.NewRealized(sales)
	summary := "Realized " + portfolio.FormatUSD(realized.Proceeds) + " · gain "

	switch {
	case realized.Uncosted == len(sales):
		return summary + "unknown"
	case realized.Uncosted > 0:
		summary += formatGain(realized.Gain) + " without " + count(realized.Uncosted, "sale") + " of unknown cost"
	default:
		summary += formatGain(realized.Gain)
	}

	if rate.Valid {
		summary += " · tax owed " + portfolio.FormatUSD(portfolio.TaxOwed(sales, rate.Decimal))
	}

	return summary
}

// saleRow renders a sale as a row of the Sales table: its day, the stock and the grant of the lot it
// was sold from, the shares and the price of one, what the sale brought in, the tax on its gain at
// rate, and the gain. The numbers are right-aligned and padded out like those of the other tables.
func saleRow(sale portfolio.Sale, rate decimal.NullDecimal) table.Row {
	row := orderRow(portfolio.Order{Sales: []portfolio.Sale{sale}}, rate, false)
	row[0] = sale.Date.Format(time.DateOnly)
	row[saleGrantColumn] = sale.Grant

	return row
}

// orderLotRow renders one sale of an order as the row under that of the order, which already says
// when it was sold: in place of that day is the one its lot was acquired on, which is what tells it
// from the other lots of the same grant. last is whether it is the last of the order.
func orderLotRow(sale portfolio.Sale, rate decimal.NullDecimal, last bool) table.Row {
	mark := lotMark
	if last {
		mark = lastLotMark
	}

	row := saleRow(sale, rate)
	row[0] = mark + " " + sale.Acquired.Format(time.DateOnly)

	return row
}

// orderRow renders an order of several lots as one row of the Sales table, with what its sales come
// to together and its number where a sale has its grant. It is marked as one that can be expanded,
// or that is. It has to have a sale.
func orderRow(order portfolio.Order, rate decimal.NullDecimal, expanded bool) table.Row {
	mark := collapsedMark
	if expanded {
		mark = expandedMark
	}

	gain := noValue
	if amount, known := order.Gain(); known {
		gain = formatGain(amount)
	}

	first := order.Sales[0]
	return table.Row{
		first.Date.Format(time.DateOnly) + " " + mark,
		first.Symbol,
		"#" + order.Number,
		fmt.Sprintf("%*s", sharesColumnWidth, order.Shares()),
		fmt.Sprintf("%*s", priceColumnWidth, portfolio.FormatUSD(order.Price())),
		fmt.Sprintf("%*s", saleAmountColumnWidth, portfolio.FormatUSD(order.Proceeds())),
		fmt.Sprintf("%*s", taxColumnWidth, orderTax(order, rate)),
		fmt.Sprintf("%*s", saleAmountColumnWidth, gain),
	}
}

// orderTax renders the tax on the gain of order at rate, which is in percent and not valid if the
// account has none. An order that is cleared has its tax checked off, whether or not folio can say
// how much it was: that it is settled is the user's to say.
func orderTax(order portfolio.Order, rate decimal.NullDecimal) string {
	tax := noValue
	if amount, known := order.Tax(rate.Decimal); known && rate.Valid {
		tax = portfolio.FormatUSD(amount)
	}

	if order.Cleared() {
		return clearedMark + " " + tax
	}

	return tax
}

// formatGain renders a gain in dollars with its sign in front, a plus as well as a minus, so that
// it reads as a change rather than as an amount.
func formatGain(gain decimal.Decimal) string {
	if gain.IsNegative() {
		return portfolio.FormatUSD(gain)
	}

	return "+" + portfolio.FormatUSD(gain)
}
