// Test Setup - läuft vor allen Tests

// Umgebungsvariablen für Tests
process.env.NODE_ENV = 'test';
process.env.PORT = '3000';
process.env.MQTT_BROKER = process.env.MQTT_BROKER || 'mqtt://localhost:1883';

// Global Timeout erhöhen
jest.setTimeout(10000);

// Mock console für sauberere Test-Ausgaben (optional)
global.console = {
    ...console,
    log: jest.fn(),
    debug: jest.fn(),
    info: jest.fn(),
    warn: jest.fn(),
    error: jest.fn(),
};

// Cleanup nach allen Tests
afterAll(async () => {
    // Datenbankverbindungen schließen
    // MQTT Connections schließen
    // etc.
});