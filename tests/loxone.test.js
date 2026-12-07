// loxone.test.js

const loxoneService = require('../src/services/loxone');

// Natives fetch mocken (global verfügbar ab Node 18+)
global.fetch = jest.fn();

describe('Loxone Service - checkConnection', () => {
    const mockCredentials = {
        host: '192.168.1.50',
        username: 'admin',
        password: 'password123'
    };

    beforeEach(() => {
        jest.clearAllMocks();
        global.fetch.mockClear();
    });

    test('sollte success: true zurückgeben, wenn der Miniserver mit 200 antwortet', async () => {
        // Simulation einer erfolgreichen Antwort
        global.fetch.mockResolvedValue({ status: 200 });

        const result = await loxoneService.checkConnection(
            mockCredentials.host,
            mockCredentials.username,
            mockCredentials.password
        );

        expect(result).toEqual({ success: true });
    });

    test('sollte einen Fehler bei falschen Zugangsdaten (401) erkennen', async () => {
        // Simulation eines Authentifizierungsfehlers
        global.fetch.mockResolvedValue({ status: 401 });

        const result = await loxoneService.checkConnection('host', 'user', 'wrong_pass');

        expect(result.success).toBe(false);
        expect(result.error).toContain('Ungültige Zugangsdaten');
    });

    test('sollte einen Timeout-Fehler abfangen', async () => {
        // Simulation eines Timeouts
        global.fetch.mockRejectedValue({
            code: 'ECONNABORTED'
        });

        const result = await loxoneService.checkConnection(mockCredentials.host, 'user', 'pass');

        expect(result.success).toBe(false);
        expect(result.error).toContain('Zeitüberschreitung');
    });
});
