// loxone.js


const loxoneService = {
    /**
     * Prüft die Verbindung zum Loxone Miniserver über die HTTP-Webschnittstelle.
     *
     * @param {string} host - Die IP-Adresse oder der Hostname des Miniservers (z.B. "192.168.1.50").
     * @param {string} username - Der Benutzername für die Authentifizierung.
     * @param {string} password - Das Passwort für die Authentifizierung.
     * @returns {Promise<{success: boolean, error?: string}>} Ein Objekt, das den Erfolg oder eine Fehlermeldung enthält.
     */
    async checkConnection(host, username, password) {
        // Protokoll sicherstellen (http:// falls nicht vorhanden)
        const baseUrl = host.startsWith('http') ? host : `http://${host}`;

        // const testUrl = `http://${host}/dev/sps/status`;

        try {
            // Wir fragen einen Standard-API-Endpunkt ab
            // Loxone nutzt Basic Auth für diese Abfragen
            const auth = Buffer.from(`${username}:${password}`).toString('base64');
            const response = await fetch(`${baseUrl}/dev/cfg/api`, {
                headers: {
                    'Authorization': `Basic ${auth}`
                },
                timeout: 5000 // 5 Sekunden Timeout
            });

            // Wenn der Status 200 ist, steht die Verbindung und die Daten sind korrekt
            if (response.status === 200) {
                return { success: true };
            } else {
                return {
                    success: false,
                    error: `Miniserver antwortete mit Status ${response.status}`
                };
            }
        } catch (error) {
            let errorMessage = 'Verbindung fehlgeschlagen';

            if (error.response) {
                // Der Server hat geantwortet, aber mit einem Fehler (z.B. 401 Unauthorized)
                if (error.response.status === 401) {
                    errorMessage = 'Ungültige Zugangsdaten (Benutzername/Passwort falsch)';
                } else if (error.response.status === 403) {
                    errorMessage = 'Zugriff verweigert (Berechtigungen prüfen)';
                } else {
                    errorMessage = `Server-Fehler: ${error.response.status}`;
                }
            } else if (error.code === 'ECONNABORTED') {
                errorMessage = 'Zeitüberschreitung (Miniserver nicht erreichbar)';
            } else if (error.code === 'ENOTFOUND' || error.code === 'ECONNREFUSED') {
                errorMessage = 'Miniserver unter dieser IP/Host nicht gefunden';
            }

            return { success: false, error: errorMessage };
        }
    }
};

module.exports = loxoneService;