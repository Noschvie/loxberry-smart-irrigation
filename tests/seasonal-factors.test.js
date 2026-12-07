
// tests/seasonal-factors.test.js

const request = require('supertest');
const express = require('express');
const Database = require('better-sqlite3');

// Mock-DB für Tests
let mockDb;
let app;

beforeAll(() => {
    // In-Memory DB für Tests
    db = new Database(':memory:');

    // Seasonal Factors Tabelle erstellen
    db.exec(`
        CREATE TABLE seasonal_factors (
            month INTEGER PRIMARY KEY,
            factor REAL DEFAULT 1.0,
            description TEXT,
            updated_at DATETIME DEFAULT CURRENT_TIMESTAMP
        )
    `);

    // Test-Daten einfügen
    const stmt = db.prepare('INSERT INTO seasonal_factors VALUES (?, ?, ?, ?)');
    for (let i = 1; i <= 12; i++) {
        stmt.run(i, 1.0, `Test Month ${i}`, new Date().toISOString());
    }

    // Express App mit Router erstellen
    app = express();
    app.use(express.json());

    // Mock für getDatabase
    jest.doMock('../src/database/init', () => ({
        getDatabase: () => mockDb
    }));

    mockDb = db;

    const seasonalFactorsRouter = require('../src/routes/seasonal-factors');
    app.use('/api/seasonal-factors', seasonalFactorsRouter);
});

afterAll(() => {
    db.close();
});

describe('Seasonal Factors API', () => {

    test('GET /api/seasonal-factors sollte alle Faktoren zurückgeben', async () => {
        const response = await request(app).get('/api/seasonal-factors');

        expect(response.status).toBe(200);
        expect(Array.isArray(response.body)).toBe(true);
        expect(response.body).toHaveLength(12);
        expect(response.body[0]).toHaveProperty('month');
        expect(response.body[0]).toHaveProperty('factor');
    });

    test('GET /api/seasonal-factors/current sollte aktuellen Monat zurückgeben', async () => {
        const response = await request(app).get('/api/seasonal-factors/current');

        expect(response.status).toBe(200);
        expect(response.body).toHaveProperty('month');
        expect(response.body).toHaveProperty('factor');
        expect(response.body).toHaveProperty('month_name');
        expect(response.body).toHaveProperty('percentage');

        // Monat sollte zwischen 1 und 12 liegen
        expect(response.body.month).toBeGreaterThanOrEqual(1);
        expect(response.body.month).toBeLessThanOrEqual(12);
    });

    test('PUT /api/seasonal-factors/:month sollte Faktor aktualisieren', async () => {
        const response = await request(app)
            .put('/api/seasonal-factors/7')
            .send({ factor: 0.85 });

        expect(response.status).toBe(200);
        expect(response.body.success).toBe(true);
        expect(response.body.factor).toBe(0.85);
        expect(response.body.month).toBe(7);

        // Prüfen ob wirklich aktualisiert wurde
        const checkResponse = await request(app).get('/api/seasonal-factors');
        const julyFactor = checkResponse.body.find(f => f.month === 7);
        expect(julyFactor.factor).toBe(0.85);
    });

    test('PUT /api/seasonal-factors/:month sollte ungültige Faktoren ablehnen', async () => {
        // Zu hoher Wert
        let response = await request(app)
            .put('/api/seasonal-factors/1')
            .send({ factor: 2.5 });
        expect(response.status).toBe(400);

        // Negativer Wert
        response = await request(app)
            .put('/api/seasonal-factors/1')
            .send({ factor: -0.5 });
        expect(response.status).toBe(400);

        // Ungültiger Monat
        response = await request(app)
            .put('/api/seasonal-factors/13')
            .send({ factor: 0.8 });
        expect(response.status).toBe(400);
    });

    test('POST /api/seasonal-factors/bulk sollte alle Faktoren aktualisieren', async () => {
        const newFactors = [0.6, 0.7, 0.8, 0.9, 1.0, 1.0, 1.0, 1.0, 0.9, 0.8, 0.7, 0.6];

        const response = await request(app)
            .post('/api/seasonal-factors/bulk')
            .send({ factors: newFactors });

        expect(response.status).toBe(200);
        expect(response.body.success).toBe(true);

        // Prüfen ob alle Faktoren aktualisiert wurden
        const checkResponse = await request(app).get('/api/seasonal-factors');
        checkResponse.body.forEach((row, index) => {
            expect(row.factor).toBe(newFactors[index]);
        });
    });

    test('POST /api/seasonal-factors/bulk sollte falsche Array-Länge ablehnen', async () => {
        const response = await request(app)
            .post('/api/seasonal-factors/bulk')
            .send({ factors: [0.5, 0.6, 0.7] }); // Nur 3 statt 12

        expect(response.status).toBe(400);
        expect(response.body.error).toContain('12');
    });
});
