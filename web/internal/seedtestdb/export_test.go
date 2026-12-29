package seedtestdb

// NewSeededMigrator lets the external test run the migrator without failing its own test.
//
//nolint:gochecknoglobals // the usual way to export for tests only
var NewSeededMigrator = newSeededMigrator
