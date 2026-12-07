// daily-check.js

const { DB_SETTINGS_KEYS, DELAYS } = require('../config/constants');
const { getBaseTopic } = require('./mqtt');
const { getMqttClient, isMqttConnected } = require('./mqtt-client');
const { getSequenceById, getAllEnabledZonesSorted, getZoneNameById, getSettingValue } = require('../database/queries');
const { isWinterLockEnabled } = require('./winter-lock');
const { fetchWeatherData, shouldSkipWateringDueToWeather } = require('./weather');
const { runZoneForMinutes } = require('./zone-runner');
const { runSequence } = require('./sequences');
const { adjustDurationForSeason } = require('./seasonal-adjustment');

function publishStatus(topic, payload) {
    const client = getMqttClient();
    if (!client || !isMqttConnected()) return;

    const baseTopic = getBaseTopic();
    client.publish(`${baseTopic}/status/daily-check${topic}`, payload, { qos: 1, retain: true });
}

function publishDetail(topic, payload) {
    const client = getMqttClient();
    if (!client || !isMqttConnected()) return;

    const baseTopic = getBaseTopic();
    client.publish(`${baseTopic}/detail/daily-check/${topic}`, payload, { qos: 1, retain: true });
}

function publishDailyCheckResult(result) {
    if (!isMqttConnected()) return;

    console.log(`📋 Prüfergebnis: ${result.reason}`);

    // Vollständiges Result mit retain (Last Known Good)
    publishStatus('', JSON.stringify(result));

    publishDetail('timestamp', result.timestamp);
    publishDetail('zones-watered', result.zonesWatered.length.toString());
    publishDetail('zones-skipped', result.zonesSkipped.length.toString());
    publishDetail('reason', result.reason);

    console.log('📤 Prüfergebnis via MQTT gesendet (retained)');
}

/**
 * Wartet auf die Fertigstellung einer Zone inkl. Inter-Zone-Delay
 * @param {string} zoneName - Name der Zone für Logging
 * @param {number} durationMinutes - Bewässerungsdauer in Minuten
 * @param {number} interZoneDelayMs - Zusätzliche Pause zwischen Zonen (ms)
 * @returns {Promise<void>}
 */
async function waitForZoneCompletion(zoneName, durationMinutes, interZoneDelayMs = DELAYS.DAILY_CHECK_INTER_ZONE) {
    const totalWaitMs = (durationMinutes * 60 * 1000) + interZoneDelayMs;
    const totalWaitMinutes = (totalWaitMs / 60000).toFixed(1);

    console.log(`⏳ Warte ${durationMinutes} Min (+ ${(interZoneDelayMs / 1000)}s Pause) bis Zone ${zoneName} fertig ist...`);

    await new Promise(resolve => setTimeout(resolve, totalWaitMs));

    console.log(`✅ Zone ${zoneName} abgeschlossen (${totalWaitMinutes} Min), fahre fort`);
}

// Tägliche Bewässerungsprüfung
async function dailyIrrigationCheck() {
    console.log('🌅 Tägliche Bewässerungsprüfung gestartet');

    const result = {
        timestamp: new Date().toISOString(),
        winterMode: false,
        rainProbability: 0,
        mode: 'zones',
        zonesWatered: [],
        zonesSkipped: [],
        sequenceRun: null,
        reason: ''
    };

    try {
        // Wintersperre prüfen
        const winterMode = await isWinterLockEnabled();

        result.winterMode = winterMode;

        if (winterMode) {
            result.reason = 'Wintersperre aktiv';
            console.log('❄️ Wintersperre aktiv - keine Bewässerung');
            publishDailyCheckResult(result);
            return;
        }

        // Forecast data remains available for the daily-check report.
        const weatherData = await fetchWeatherData();
        result.rainProbability = weatherData?.forecast?.rainProbability || 0;

        // Modus laden
        const mode = await getSettingValue(DB_SETTINGS_KEYS.DAILY_CHECK_MODE, 'zones');
        result.mode = mode;

        if (mode === 'sequence') {
            // SEQUENZ-MODUS
            const sequenceIdValue = await getSettingValue(DB_SETTINGS_KEYS.DAILY_CHECK_SEQUENCE_ID, null);
            const sequenceId = sequenceIdValue ? parseInt(sequenceIdValue) : null;

            if (!sequenceId) {
                result.reason = 'Keine Sequenz ausgewählt';
                console.log('⚠️ Sequenz-Modus aktiv, aber keine Sequenz konfiguriert');
                publishDailyCheckResult(result);
                return;
            }

            const sequence = await getSequenceById(sequenceId);

            if (!sequence) {
                result.reason = 'Sequenz nicht gefunden';
                console.log(`⚠️ Sequenz #${sequenceId} nicht gefunden`);
                publishDailyCheckResult(result);
                return;
            }

            console.log(`🔄 Starte Sequenz "${sequence.name}"`);
            result.sequenceRun = {
                id: sequence.id,
                name: sequence.name
            };

            const zones = JSON.parse(sequence.zones);

            try {
                if (await shouldSkipWateringDueToWeather()) {
                    result.reason = 'Automatische Bewässerung wegen Wetterbedingungen oder fehlender Wetterdaten übersprungen';
                    publishDailyCheckResult(result);
                    return;
                }
                const seqSummary = await runSequence(zones, sequence.id, {
                    trigger_type: 'daily_check',
                    trigger_source: 'automatic_sequence'
                });

                // Ergebnislisten bauen (nur erfolgreich ausgeführte in zonesWatered)
                result.zonesWatered = [];
                result.zonesSkipped = [];

                for (const zr of seqSummary.zones) {
                    const name = await getZoneNameById(zr.zone_id);

                    if (zr.ok) {
                        result.zonesWatered.push({
                            id: zr.zone_id,
                            name,
                            duration: zr.duration
                        });
                    } else {
                        result.zonesSkipped.push({
                            id: zr.zone_id,
                            name,
                            reason: zr.error || 'Unbekannter Fehler'
                        });
                    }
                }

                result.reason =
                    `Sequenz "${sequence.name}" abgeschlossen: ` +
                    `${result.zonesWatered.length} Zonen ok, ${result.zonesSkipped.length} Fehler`;

                publishDailyCheckResult(result);
            } catch (error) {
                console.error('❌ Fehler beim Ausführen der Sequenz im Daily-Check:', error);
                result.reason = 'Fehler: ' + (error?.message || String(error));
                publishDailyCheckResult(result);
            }

        } else {
            // EINZELZONEN-MODUS
            const zones = await getAllEnabledZonesSorted();

            for (const zone of zones) {
                if (zone.moisture !== null && zone.moisture > zone.moisture_threshold) {
                    console.log(`💧 Zone ${zone.name}: Feuchtigkeit OK (${zone.moisture}%)`);
                    result.zonesSkipped.push({
                        id: zone.id,
                        name: zone.name,
                        reason: `Feuchtigkeit ${zone.moisture}% über Schwellwert ${zone.moisture_threshold}%`
                    });
                    continue;
                }

                const baseDuration = zone.default_duration || 10;
                const adjustment = await adjustDurationForSeason(baseDuration);
                const duration = adjustment.adjusted;

                // Überspringe Zonen mit zu geringer Dauer (z.B. bei 0% saisonaler Anpassung)
                if (duration < 1) {
                    console.log(`⏭️ Zone ${zone.name} übersprungen: Dauer nach saisonaler Anpassung zu gering (${duration} Min)`);
                    result.zonesSkipped.push({
                        id: zone.id,
                        name: zone.name,
                        reason: adjustment.reason || 'Saisonale Anpassung: Dauer zu gering'
                    });
                    continue;
                }

                if (await shouldSkipWateringDueToWeather()) {
                    result.reason = 'Automatische Bewässerung wegen Wetterbedingungen oder fehlender Wetterdaten übersprungen';
                    result.zonesSkipped.push({
                        id: zone.id,
                        name: zone.name,
                        reason: result.reason
                    });
                    publishDailyCheckResult(result);
                    return;
                }

                console.log(`🚿 Starte Zone ${zone.name} für ${duration} Min (Basis: ${baseDuration} Min, Faktor: ${(adjustment.factor * 100).toFixed(0)}%)`);

                try {
                    await runZoneForMinutes(
                        zone.id,
                        duration,
                        {
                            trigger_type: 'daily_check',
                            trigger_source: 'automatic_zones',
                            seasonal_factor: adjustment.factor
                        },
                        {
                            trigger_type: 'daily_check',
                            trigger_source: 'automatic_zones'
                        }
                    );

                    result.zonesWatered.push({
                        id: zone.id,
                        name: zone.name,
                        duration: duration
                    });

                    // Warte die komplette Dauer der Zone + Pause zwischen Zonen
                    await waitForZoneCompletion(zone.name, duration);

                } catch (error) {
                    console.error(`❌ Fehler bei Zone ${zone.name}:`, error);
                    result.zonesSkipped.push({
                        id: zone.id,
                        name: zone.name,
                        reason: error.message || 'Unbekannter Fehler'
                    });
                }
            }

            result.reason = `${result.zonesWatered.length} Zonen bewässert, ${result.zonesSkipped.length} übersprungen`;
            publishDailyCheckResult(result);
        }

    } catch (error) {
        console.error('❌ Fehler bei täglicher Bewässerungsprüfung:', error);
        result.reason = 'Fehler: ' + error.message;
        publishDailyCheckResult(result);
    }
}

module.exports = {
    dailyIrrigationCheck
};
