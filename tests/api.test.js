const request = require('supertest');
const path = require('path');
const fs = require('fs');
const Database = require('better-sqlite3');

// App Setup
let app;
let server;
let db;

beforeAll(async () => {
    // Test-Datenbank erstellen
    const testDbPath = path.join(__dirname, '..', 'data', 'test.db');

    // Datenverzeichnis sicherstellen
    fs.mkdirSync(path.dirname(testDbPath), { recursive: true });

    // Alte Test-DB löschen
    if (fs.existsSync(testDbPath)) {
        fs.unlinkSync(testDbPath);
    }

    // Neue Test-DB erstellen
    db = new Database(testDbPath);

    // Schema erstellen
    db.exec(`CREATE TABLE zones (
        id INTEGER PRIMARY KEY,
        name TEXT,
        control_method TEXT DEFAULT 'loxone',
        tasmota_topic TEXT,
        tasmota_relay INTEGER DEFAULT 1,
        enabled INTEGER DEFAULT 1
    )`);

    // Test-Daten einfügen
    db.exec(`INSERT INTO zones (id, name, control_method) VALUES 
        (1, 'Test Zone 1', 'loxone'),
        (2, 'Test Zone 2', 'tasmota')
    `);

    // Express App importieren (muss exportiert werden)
    const express = require('express');
    app = express();
    app.use(express.json());

    // Mock globale Variablen
    global.db = db;
    global.mqttClient = {
        connected: true,
        publish: jest.fn(),
        subscribe: jest.fn()
    };
    global.mqttConfig = {
        enabled: true,
        broker: process.env.MQTT_BROKER,
        baseTopic: 'irrigation',
        connected: true
    };

    // Server starten
    server = app.listen(3000);
});

afterAll(async () => {
    // Cleanup
    if (server) {
        await new Promise(resolve => server.close(resolve));
    }
    if (db) {
        db.close();
    }
});

describe('Tasmota API Endpoints', () => {
    describe('GET /api/control-methods', () => {
        it('should return available control methods', async () => {
            const response = await request(app)
                .get('/api/control-methods')
                .expect('Content-Type', /json/)
                .expect(200);

            expect(response.body).toHaveProperty('methods');
            expect(response.body.methods).toHaveLength(3);
            expect(response.body.methods).toEqual(
                expect.arrayContaining([
                    expect.objectContaining({ value: 'loxone' }),
                    expect.objectContaining({ value: 'tasmota' }),
                    expect.objectContaining({ value: 'mqtt' })
                ])
            );
        });

        it('should include MQTT status', async () => {
            const response = await request(app)
                .get('/api/control-methods')
                .expect(200);

            expect(response.body).toHaveProperty('mqtt_connected');
            expect(response.body).toHaveProperty('mqtt_enabled');
        });
    });

    describe('PUT /api/zones/:id/control', () => {
        it('should update zone control method', async () => {
            const response = await request(app)
                .put('/api/zones/1/control')
                .send({
                    control_method: 'tasmota',
                    tasmota_topic: 'garden_valve_1',
                    tasmota_relay: 1
                })
                .expect(200);

            expect(response.body).toHaveProperty('success', true);
            expect(response.body).toHaveProperty('control_method', 'tasmota');
        });

        it('should return 404 for non-existent zone', async () => {
            const response = await request(app)
                .put('/api/zones/999/control')
                .send({ control_method: 'loxone' })
                .expect(404);

            expect(response.body).toHaveProperty('error');
        });

        it('should validate control_method', async () => {
            const response = await request(app)
                .put('/api/zones/1/control')
                .send({ control_method: 'invalid' })
                .expect(400);
        });
    });

    describe('POST /api/tasmota/test', () => {
        it('should return 503 when MQTT not connected', async () => {
            global.mqttClient.connected = false;

            await request(app)
                .post('/api/tasmota/test')
                .send({ topic: 'test_device' })
                .expect(503);

            global.mqttClient.connected = true; // Reset
        });

        it('should return 400 without topic', async () => {
            await request(app)
                .post('/api/tasmota/test')
                .send({})
                .expect(400);
        });

        it('should test Tasmota device', async () => {
            // Mock MQTT response
            global.mqttClient.publish = jest.fn((topic, payload, options, callback) => {
                callback(null);
            });

            const response = await request(app)
                .post('/api/tasmota/test')
                .send({
                    topic: 'test_valve',
                    relay: 1
                })
                .expect(200);

            expect(response.body).toHaveProperty('success', true);
        });
    });

    describe('GET /api/zones/control-stats', () => {
        it('should return control statistics', async () => {
            const response = await request(app)
                .get('/api/zones/control-stats')
                .expect(200);

            expect(response.body).toHaveProperty('success', true);
            expect(response.body).toHaveProperty('stats');
            expect(Array.isArray(response.body.stats)).toBe(true);
            expect(response.body).toHaveProperty('mqtt_required');
            expect(response.body).toHaveProperty('mqtt_connected');
        });

        it('should calculate MQTT requirement correctly', async () => {
            const response = await request(app)
                .get('/api/zones/control-stats')
                .expect(200);

            // Zone 2 ist tasmota, also MQTT required
            expect(response.body.mqtt_required).toBe(true);
        });
    });
});
