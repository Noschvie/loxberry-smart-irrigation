#!/usr/bin/env node
// database_migration_runner.js
// Führt Datenbank-Migrationen aus

const { runMigration } = require('./database/migrations/001_add_seasonal_factors');

console.log('🔄 Starte Datenbank-Migration...');
runMigration();
