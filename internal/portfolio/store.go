// Package portfolio holds folio's domain logic: the lots, grants and vests an account is made of,
// what they are worth, and the SQLite store that persists them.
package portfolio

import (
	"database/sql"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"slices"
	"time"

	"github.com/jmoiron/sqlx"
	migrate "github.com/rubenv/sql-migrate"
	"github.com/shopspring/decimal"
	_ "modernc.org/sqlite" // the database driver, which is SQLite in Go, so that folio builds without a C compiler
)

//go:embed migrations/*.sql
var migrationsFS embed.FS

// migrations are the schema migrations embedded in the binary, in the order they apply.
var migrations = migrate.EmbedFileSystemMigrationSource{
	FileSystem: migrationsFS,
	Root:       "migrations",
}

// SQLiteStore is a Store backed by a SQLite database.
type SQLiteStore struct {
	db *sqlx.DB
}

// NewStore opens a SQLite database at dsn - a file path, or ":memory:" for a database that only
// ever lives in memory. It does not touch the schema; call Migrate explicitly once the store is
// ready to be used against a fresh or outdated database. The returned store keeps a single
// connection open: SQLite only supports one writer at a time, so pooling multiple connections
// buys nothing and would, for an in-memory dsn, silently scatter data across unrelated empty
// databases instead of one shared one. That one connection is also why the settings NewStore makes
// on it hold for as long as the store is open.
func NewStore(dsn string) (*SQLiteStore, error) {
	if dsn != ":memory:" {
		if err := createPrivate(dsn); err != nil {
			return nil, err
		}
	}

	// Left to itself the driver writes a time the way Go prints one. Asked for SQLite's format it
	// writes what the driver before it did, so a database reads the same whichever of them wrote it.
	db, err := sqlx.Open("sqlite", dsn+"?_time_format=sqlite")
	if err != nil {
		return nil, err
	}

	db.SetMaxOpenConns(1)

	// The TUI and a status bar widget open the same file at the same time, and both save quotes. In
	// WAL mode a reader does not block a writer, and with a busy timeout a writer waits for the
	// other to finish instead of failing at once with "database is locked".
	if _, err := db.Exec(`PRAGMA journal_mode = WAL; PRAGMA busy_timeout = 5000`); err != nil {
		return nil, err
	}

	return &SQLiteStore{db: db}, nil
}

// createPrivate makes sure that there is a file at path which only its owner can read and write.
// SQLite would create the database itself, readable by everyone the umask lets in, and an account
// is nobody's business but its owner's. The files that SQLite keeps next to the database get the
// permissions of the database when it creates them. A database that is there already may have been
// made before folio did this, so it and the files next to it lose what others were allowed.
func createPrivate(path string) error {
	file, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600) //nolint:gosec // the path is the user's choice of a database
	if err != nil {
		return err
	}

	if err := file.Close(); err != nil {
		return err
	}

	for _, existing := range []string{path, path + "-wal", path + "-shm"} {
		if err := os.Chmod(existing, 0o600); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}

	return nil
}

// Migrate applies every pending schema migration embedded in the binary; it is a no-op if the
// database is already current. NewStore never calls this on its own - the portfolio package leaves
// it up to the caller, and the folio CLI calls it on every startup, which is enough to create a
// fresh database and keep an existing one current without a separate step.
func (s *SQLiteStore) Migrate() error {
	_, err := migrate.Exec(s.db.DB, "sqlite3", migrations, migrate.Up)
	if err != nil {
		return fmt.Errorf("apply migrations: %w", err)
	}

	return nil
}

// Lots lists every lot in the order they were acquired, and lots of the same day in the order they
// were saved. A lot that a vest was released into comes with the name of the vest's grant.
func (s *SQLiteStore) Lots() ([]Lot, error) {
	var rows []struct {
		ID       int                 `db:"id"`
		Symbol   string              `db:"symbol"`
		Shares   decimal.Decimal     `db:"shares"`
		Acquired time.Time           `db:"acquired_on"`
		Cost     decimal.NullDecimal `db:"cost"`
		Grant    string              `db:"grant_name"`
	}

	err := s.db.Select(&rows, `
		SELECT lots.id, lots.symbol, lots.shares, lots.acquired_on, lots.cost, coalesce(grants.name, '') AS grant_name
		FROM lots
			LEFT JOIN vests ON vests.id = lots.vest_id
			LEFT JOIN grants ON grants.id = vests.grant_id
		ORDER BY lots.acquired_on, lots.id`)
	if err != nil {
		return nil, err
	}

	sold, err := soldShares(s.db)
	if err != nil {
		return nil, err
	}

	lots := make([]Lot, len(rows))
	for i, r := range rows {
		lots[i] = Lot{
			ID:       r.ID,
			Symbol:   r.Symbol,
			Shares:   r.Shares,
			Acquired: r.Acquired,
			Cost:     r.Cost.Decimal,
			Sold:     sold[r.ID],
			Grant:    r.Grant,
		}
	}

	return lots, nil
}

// soldShares returns how many shares have been sold from each lot that has sales, by the ID of the lot.
// The shares are added up here rather than by the database, which would do it in floating point.
func soldShares(db sqlx.Queryer) (map[int]decimal.Decimal, error) {
	var rows []struct {
		LotID  int             `db:"lot_id"`
		Shares decimal.Decimal `db:"shares"`
	}
	if err := sqlx.Select(db, &rows, `SELECT lot_id, shares FROM sales`); err != nil {
		return nil, err
	}

	sold := make(map[int]decimal.Decimal)
	for _, r := range rows {
		sold[r.LotID] = sold[r.LotID].Add(r.Shares)
	}

	return sold, nil
}

// SaveLot records a lot, which has to be valid: a new one if its ID is zero, and otherwise it
// replaces the lot with that ID, which has to exist. A lot that a vest was released into stays that
// vest's whatever else about it is replaced, and with it the grant it is from. A lot cannot be
// replaced by one with fewer shares than were sold from it, nor by one of another stock if it was sold
// in one order with other lots, which an order has only one stock for.
func (s *SQLiteStore) SaveLot(lot Lot) error {
	if err := lot.Validate(); err != nil {
		return err
	}

	if lot.ID == 0 {
		_, err := s.db.Exec(
			`INSERT INTO lots (symbol, shares, acquired_on, cost) VALUES (?, ?, ?, ?)`,
			lot.Symbol, lot.Shares, lot.Acquired.Format(time.DateOnly), nullable(lot.Cost),
		)

		return err
	}

	tx, err := s.db.Beginx()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }() // does nothing once the transaction is committed

	sold, err := soldShares(tx)
	if err != nil {
		return err
	}
	if sold[lot.ID].GreaterThan(lot.Shares) {
		return fmt.Errorf("%s shares of the lot were sold, which is more than %s", sold[lot.ID], lot.Shares)
	}

	result, err := tx.Exec(
		`UPDATE lots SET symbol = ?, shares = ?, acquired_on = ?, cost = ? WHERE id = ?`,
		lot.Symbol, lot.Shares, lot.Acquired.Format(time.DateOnly), nullable(lot.Cost), lot.ID,
	)
	if err != nil {
		return err
	}

	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return fmt.Errorf("no lot with ID %d", lot.ID)
	}

	var orders []string
	if err := tx.Select(&orders, `SELECT DISTINCT order_number FROM sales WHERE lot_id = ?`, lot.ID); err != nil {
		return err
	}
	for _, number := range orders {
		if err := validateOrder(tx, number); err != nil {
			return fmt.Errorf("the lot was sold together with others: %w", err)
		}
	}

	return tx.Commit()
}

// nullable is cost the way the database holds it: NULL for a cost of zero, which stands for a cost
// that is not known, so that it does not read as shares that were free.
func nullable(cost decimal.Decimal) decimal.NullDecimal {
	return decimal.NullDecimal{Decimal: cost, Valid: !cost.IsZero()}
}

// DeleteLot deletes the lot with the given ID, which has to exist. A lot that shares were sold from
// is kept until its sales are deleted: they would be left without the shares they sold.
func (s *SQLiteStore) DeleteLot(id int) error {
	var sales int
	if err := s.db.Get(&sales, `SELECT count(*) FROM sales WHERE lot_id = ?`, id); err != nil {
		return err
	}
	switch {
	case sales == 1:
		return errors.New("the lot has 1 sale: delete it first")
	case sales > 1:
		return fmt.Errorf("the lot has %d sales: delete them first", sales)
	}

	result, err := s.db.Exec(`DELETE FROM lots WHERE id = ?`, id)
	if err != nil {
		return err
	}

	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return fmt.Errorf("no lot with ID %d", id)
	}

	return nil
}

// Sales lists every sale in the order of their days, and sales of the same day in the order they
// were saved, each with the stock, the cost, the grant and the day of the lot it was sold from.
func (s *SQLiteStore) Sales() ([]Sale, error) {
	var rows []struct {
		ID       int                 `db:"id"`
		LotID    int                 `db:"lot_id"`
		Date     time.Time           `db:"sold_on"`
		Shares   decimal.Decimal     `db:"shares"`
		Price    decimal.Decimal     `db:"price"`
		Note     string              `db:"note"`
		Cleared  bool                `db:"cleared"`
		Order    string              `db:"order_number"`
		Symbol   string              `db:"symbol"`
		Cost     decimal.NullDecimal `db:"cost"`
		Grant    string              `db:"grant_name"`
		Acquired time.Time           `db:"acquired_on"`
	}

	err := s.db.Select(&rows, `
		SELECT sales.id, sales.lot_id, sales.sold_on, sales.shares, sales.price, sales.note, sales.cleared, sales.order_number,
			lots.symbol, lots.cost, lots.acquired_on, coalesce(grants.name, '') AS grant_name
		FROM sales
			JOIN lots ON lots.id = sales.lot_id
			LEFT JOIN vests ON vests.id = lots.vest_id
			LEFT JOIN grants ON grants.id = vests.grant_id
		ORDER BY sales.sold_on, sales.id`)
	if err != nil {
		return nil, err
	}

	sales := make([]Sale, len(rows))
	for i, r := range rows {
		sales[i] = Sale{
			ID:       r.ID,
			LotID:    r.LotID,
			Date:     r.Date,
			Shares:   r.Shares,
			Price:    r.Price,
			Note:     r.Note,
			Cleared:  r.Cleared,
			Order:    r.Order,
			Symbol:   r.Symbol,
			Cost:     r.Cost.Decimal,
			Grant:    r.Grant,
			Acquired: r.Acquired,
		}
	}

	return sales, nil
}

// SaveSale records a new sale by itself, as SaveSales does several.
func (s *SQLiteStore) SaveSale(sale Sale) error {
	return s.SaveSales([]Sale{sale})
}

// SaveSales records new sales of shares of the lots they name, such as those of one order, all of
// them or none. Every sale has to be valid. Its lot has to exist, to have been acquired by the day of
// the sale, and to have that many shares left once its earlier sales are taken off. Its order, if it
// has one, has to be of its stock and day, with the sales of that order that are there already.
func (s *SQLiteStore) SaveSales(sales []Sale) error {
	tx, err := s.db.Beginx()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }() // does nothing once the transaction is committed

	for _, sale := range sales {
		if err := saveSale(tx, sale); err != nil {
			return err
		}
		if err := validateOrder(tx, sale.Order); err != nil {
			return err
		}
	}

	return tx.Commit()
}

// saveSale records sale as a part of tx.
func saveSale(tx *sqlx.Tx, sale Sale) error {
	if err := sale.Validate(); err != nil {
		return err
	}

	var lot struct {
		Shares   decimal.Decimal `db:"shares"`
		Acquired time.Time       `db:"acquired_on"`
	}
	err := tx.Get(&lot, `SELECT shares, acquired_on FROM lots WHERE id = ?`, sale.LotID)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return fmt.Errorf("no lot with ID %d", sale.LotID)
	case err != nil:
		return err
	case sale.Date.Before(lot.Acquired):
		return fmt.Errorf("the lot was only acquired on %s", lot.Acquired.Format(time.DateOnly))
	}

	var sold []decimal.Decimal
	if err := tx.Select(&sold, `SELECT shares FROM sales WHERE lot_id = ?`, sale.LotID); err != nil {
		return err
	}

	left := lot.Shares
	for _, shares := range sold {
		left = left.Sub(shares)
	}
	if sale.Shares.GreaterThan(left) {
		return fmt.Errorf("the lot has %s shares left, not %s", left, sale.Shares)
	}

	_, err = tx.Exec(
		`INSERT INTO sales (lot_id, sold_on, shares, price, note, order_number) VALUES (?, ?, ?, ?, ?, ?)`,
		sale.LotID, sale.Date.Format(time.DateOnly), sale.Shares, sale.Price, sale.Note, sale.Order,
	)

	return err
}

// validateOrder checks that the sales that have number in tx, which may have changed them, are still
// one order. Sales without a number are not in any order together.
func validateOrder(tx *sqlx.Tx, number string) error {
	if number == "" {
		return nil
	}

	var rows []struct {
		Symbol string    `db:"symbol"`
		Date   time.Time `db:"sold_on"`
	}
	err := tx.Select(&rows, `
		SELECT lots.symbol, sales.sold_on
		FROM sales JOIN lots ON lots.id = sales.lot_id
		WHERE sales.order_number = ?
		ORDER BY sales.id`, number)
	if err != nil {
		return err
	}

	order := Order{Number: number}
	for _, r := range rows {
		order.Sales = append(order.Sales, Sale{Symbol: r.Symbol, Date: r.Date})
	}

	return order.Validate()
}

// ClearSales marks the sales with the given IDs as cleared, or as not cleared: whether the tax on
// them is settled with the tax office. Every one of them has to exist, or none is changed, so that
// the sales of a year are cleared together or not at all.
func (s *SQLiteStore) ClearSales(ids []int, cleared bool) error {
	tx, err := s.db.Beginx()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }() // does nothing once the transaction is committed

	if err := execForSales(tx, ids, `UPDATE sales SET cleared = ? WHERE id = ?`, cleared); err != nil {
		return err
	}

	return tx.Commit()
}

// SetOrder makes the sales with the given IDs part of the order with that number, together with the
// sales that have it already, or of no order if the number is empty. Every one of them has to exist
// and to be of the stock and the day of the order, or none is changed.
func (s *SQLiteStore) SetOrder(ids []int, number string) error {
	tx, err := s.db.Beginx()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }() // does nothing once the transaction is committed

	if err := execForSales(tx, ids, `UPDATE sales SET order_number = ? WHERE id = ?`, number); err != nil {
		return err
	}
	if err := validateOrder(tx, number); err != nil {
		return err
	}

	return tx.Commit()
}

// execForSales runs statement in tx for every sale in ids, whose ID it takes after args. It fails on
// one that does not exist.
func execForSales(tx *sqlx.Tx, ids []int, statement string, args ...any) error {
	for _, id := range ids {
		result, err := tx.Exec(statement, append(slices.Clone(args), id)...)
		if err != nil {
			return err
		}

		n, err := result.RowsAffected()
		if err != nil {
			return err
		}
		if n == 0 {
			return fmt.Errorf("no sale with ID %d", id)
		}
	}

	return nil
}

// DeleteSales deletes the sales with the given IDs, such as those of one order, all of them or none
// if one does not exist. Their shares are their lots' again.
func (s *SQLiteStore) DeleteSales(ids []int) error {
	tx, err := s.db.Beginx()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }() // does nothing once the transaction is committed

	if err := execForSales(tx, ids, `DELETE FROM sales WHERE id = ?`); err != nil {
		return err
	}

	return tx.Commit()
}

// Grants lists every grant in the order they were saved, each with its vests in the order of
// their days.
func (s *SQLiteStore) Grants() ([]Grant, error) {
	var grants []Grant
	if err := s.db.Select(&grants, `SELECT id, name, symbol FROM grants ORDER BY id`); err != nil {
		return nil, err
	}

	// A vest is released once a lot points at it.
	var rows []struct {
		ID       int             `db:"id"`
		GrantID  int             `db:"grant_id"`
		Date     time.Time       `db:"vests_on"`
		Shares   decimal.Decimal `db:"shares"`
		Released bool            `db:"released"`
	}
	err := s.db.Select(&rows, `
		SELECT id, grant_id, vests_on, shares, EXISTS (SELECT 1 FROM lots WHERE lots.vest_id = vests.id) AS released
		FROM vests
		ORDER BY vests_on, id`)
	if err != nil {
		return nil, err
	}

	for i := range grants {
		for _, r := range rows {
			if r.GrantID == grants[i].ID {
				vest := Vest{ID: r.ID, Date: r.Date, Shares: r.Shares, Released: r.Released}
				grants[i].Vests = append(grants[i].Vests, vest)
			}
		}
	}

	return grants, nil
}

// SaveGrant records a new grant together with its vests, all of them or none.
func (s *SQLiteStore) SaveGrant(grant Grant) error {
	tx, err := s.db.Beginx()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }() // does nothing once the transaction is committed

	result, err := tx.Exec(`INSERT INTO grants (name, symbol) VALUES (?, ?)`, grant.Name, grant.Symbol)
	if err != nil {
		return err
	}

	grantID, err := result.LastInsertId()
	if err != nil {
		return err
	}

	for _, vest := range grant.Vests {
		_, err := tx.Exec(
			`INSERT INTO vests (grant_id, vests_on, shares) VALUES (?, ?, ?)`,
			grantID, vest.Date.Format(time.DateOnly), vest.Shares,
		)
		if err != nil {
			return err
		}
	}

	return tx.Commit()
}

// DeleteGrant deletes the grant with the given ID, which has to exist, together with its vests. The
// lots its vests were released into stay, and no longer say which vest they came from.
func (s *SQLiteStore) DeleteGrant(id int) error {
	tx, err := s.db.Beginx()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }() // does nothing once the transaction is committed

	_, err = tx.Exec(`UPDATE lots SET vest_id = NULL WHERE vest_id IN (SELECT id FROM vests WHERE grant_id = ?)`, id)
	if err != nil {
		return err
	}

	if _, err := tx.Exec(`DELETE FROM vests WHERE grant_id = ?`, id); err != nil {
		return err
	}

	result, err := tx.Exec(`DELETE FROM grants WHERE id = ?`, id)
	if err != nil {
		return err
	}

	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return fmt.Errorf("no grant with ID %d", id)
	}

	return tx.Commit()
}

// ReleaseVest turns the vest with the given ID into a lot of its grant's stock, acquired on the day
// of the vest and holding shares, the number that actually arrived: more than none, and no more than
// vested. cost is what one share was worth that day, which is what the lot cost, or zero if that is
// not known. The vest counts as released from then on, for as long as that lot exists, and cannot be
// released a second time.
func (s *SQLiteStore) ReleaseVest(id int, shares, cost decimal.Decimal) error {
	if !shares.IsPositive() {
		return errors.New("a vest must release more than 0 shares")
	}

	tx, err := s.db.Beginx()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }() // does nothing once the transaction is committed

	var vest struct {
		Date     time.Time       `db:"vests_on"`
		Shares   decimal.Decimal `db:"shares"`
		Released bool            `db:"released"`
	}
	err = tx.Get(&vest, `
		SELECT vests_on, shares, EXISTS (SELECT 1 FROM lots WHERE lots.vest_id = vests.id) AS released
		FROM vests
		WHERE id = ?`, id)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return fmt.Errorf("no vest with ID %d", id)
	case err != nil:
		return err
	case vest.Released:
		return fmt.Errorf("the vest of %s is released already", vest.Date.Format(time.DateOnly))
	case shares.GreaterThan(vest.Shares):
		return fmt.Errorf("the vest of %s has %s shares, not %s", vest.Date.Format(time.DateOnly), vest.Shares, shares)
	}

	_, err = tx.Exec(`
		INSERT INTO lots (symbol, shares, acquired_on, cost, vest_id)
		SELECT grants.symbol, ?, vests.vests_on, ?, vests.id
		FROM vests JOIN grants ON grants.id = vests.grant_id
		WHERE vests.id = ?`,
		shares, nullable(cost), id,
	)
	if err != nil {
		return err
	}

	return tx.Commit()
}

// Quotes returns the latest quote the database has of every symbol it has one of, by symbol. The
// database is the cache of the prices: what comes back is as old as the last SaveQuote.
func (s *SQLiteStore) Quotes() (map[string]Quote, error) {
	var rows []struct {
		Symbol        string          `db:"symbol"`
		Price         decimal.Decimal `db:"price"`
		PreviousClose decimal.Decimal `db:"previous_close"`
		Currency      string          `db:"currency"`
		At            time.Time       `db:"quoted_at"`
	}

	if err := s.db.Select(&rows, `SELECT symbol, price, previous_close, currency, quoted_at FROM quotes`); err != nil {
		return nil, err
	}

	quotes := make(map[string]Quote, len(rows))
	for _, r := range rows {
		quotes[r.Symbol] = Quote{
			Symbol:        r.Symbol,
			Price:         r.Price,
			PreviousClose: r.PreviousClose,
			Currency:      r.Currency,
			// The driver reads the time in a zone of its own that is zero hours off UTC, which is
			// the same instant and not the same value to compare.
			At: r.At.UTC(),
		}
	}

	return quotes, nil
}

// SaveQuote records quote as the latest of its symbol, in place of the one before. Its time is
// stored to the whole second and in UTC.
func (s *SQLiteStore) SaveQuote(quote Quote) error {
	_, err := s.db.Exec(`
		INSERT INTO quotes (symbol, price, previous_close, currency, quoted_at) VALUES (?, ?, ?, ?, ?)
		ON CONFLICT (symbol) DO UPDATE SET
			price = excluded.price,
			previous_close = excluded.previous_close,
			currency = excluded.currency,
			quoted_at = excluded.quoted_at`,
		quote.Symbol, quote.Price, quote.PreviousClose, quote.Currency, quote.At.UTC().Truncate(time.Second),
	)

	return err
}

// ErrNotSet is what GetConfig fails with for a key of the configuration that has no value.
var ErrNotSet = errors.New("not set")

// GetConfig returns the value of the configuration that key is set to, as it was set, and fails
// with ErrNotSet if it is not set. The configuration holds what applies to the whole account
// rather than to a lot or a grant. The store does not know what a key means or what its value
// has to look like: whoever sets a value is the one to check it.
func (s *SQLiteStore) GetConfig(key string) (string, error) {
	var value string
	err := s.db.Get(&value, `SELECT value FROM settings WHERE name = ?`, key)
	if errors.Is(err, sql.ErrNoRows) {
		return "", fmt.Errorf("%s is %w", key, ErrNotSet)
	}

	return value, err
}

// SetConfig sets key of the configuration to value, in place of the one before.
func (s *SQLiteStore) SetConfig(key, value string) error {
	_, err := s.db.Exec(`
		INSERT INTO settings (name, value) VALUES (?, ?)
		ON CONFLICT (name) DO UPDATE SET value = excluded.value`,
		key, value,
	)

	return err
}

// UnsetConfig takes the value of key out of the configuration, which leaves the key as it was
// before it was first set: GetConfig fails with ErrNotSet. A key that has no value is left alone.
// Not set is the row not being there rather than an empty value, so that there is one way to tell.
func (s *SQLiteStore) UnsetConfig(key string) error {
	_, err := s.db.Exec(`DELETE FROM settings WHERE name = ?`, key)
	return err
}

// Close closes the database.
func (s *SQLiteStore) Close() error {
	return s.db.Close()
}
