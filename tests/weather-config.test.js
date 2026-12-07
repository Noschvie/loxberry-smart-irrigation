const { normalizeWeatherConfig } = require('../src/config/loader');

describe('weather configuration migration', () => {
    it('migrates legacy coordinates and keeps the millimeter threshold', () => {
        const config = normalizeWeatherConfig({
            provider: 'open-meteo',
            lat: 48.99,
            lon: 16.66,
            rainAmountThreshold: 3.5,
            rainThreshold: 70,
            enabled: false
        });

        expect(config.location).toEqual({ latitude: 48.99, longitude: 16.66 });
        expect(config.rain.thresholdMm).toBe(3.5);
        expect(config).not.toHaveProperty('enabled');
        expect(config).not.toHaveProperty('rainThreshold');
        expect(config).not.toHaveProperty('rainAmountThreshold');
    });

    it('does not interpret the legacy rain probability as millimeters', () => {
        const config = normalizeWeatherConfig({ rainThreshold: 70 });

        expect(config.rain.thresholdMm).toBe(2);
        expect(config.rain.forecastDays).toBe(1);
        expect(config.temperature.minimumCelsius).toBe(5);
    });

    it('preserves the structured weather configuration', () => {
        const config = normalizeWeatherConfig({
            location: { latitude: 12, longitude: 34 },
            rain: { thresholdMm: 1, forecastDays: 3 },
            temperature: { minimumCelsius: 7 }
        });

        expect(config.location).toEqual({ latitude: 12, longitude: 34 });
        expect(config.rain).toEqual({ thresholdMm: 1, forecastDays: 3 });
        expect(config.temperature.minimumCelsius).toBe(7);
    });
});
