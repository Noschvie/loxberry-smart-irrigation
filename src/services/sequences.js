// sequences.js
// Sequenzen ausführen

const { adjustSequenceForSeason, getSeasonalFactor } = require('./seasonal-adjustment');
const { runZoneInSequence, stopZoneAndClearTimer } = require('./zone-runner');
const { DELAYS } = require('../config/constants');

// Tracking für laufende Sequenzen
const activeSequences = new Map(); // sequenceId -> { controller, promise, startedAt }

async function runSequence(zones, sequenceId = null, context = {}) {
    // Neuer AbortController für diese Sequenz
    const controller = new AbortController();

    // Promise erstellen und registrieren
    const sequencePromise = executeSequence(zones, sequenceId, context, controller.signal);
    activeSequences.set(sequenceId, {
        controller,
        promise: sequencePromise,
        startedAt: new Date().toISOString()
    });

    try {
        return await sequencePromise;
    } finally {
        activeSequences.delete(sequenceId);
    }
}

async function executeSequence(zones, sequenceId = null, context = {}, signal = null) {
    console.log(`🔄 Sequenz #${sequenceId} wird ausgeführt...`);

    // Saisonale Anpassung auf die gesamte Sequenz anwenden
    const seasonalFactor = await getSeasonalFactor();
    const adjustedZones = await adjustSequenceForSeason(zones);

    console.log(`🌍 Saisonale Anpassung: ${(seasonalFactor * 100).toFixed(0)}% der Basisdauer`);

    const startedAt = new Date().toISOString();

    const summary = {
        sequenceId,
        startedAt,
        finishedAt: null,
        zones: [],
        seasonal_factor: seasonalFactor,
        zonesSucceeded: 0,
        zonesFailed: 0,
        zonesSkipped: 0,
        aborted: false,
    };

    // Basis-Validierung (verhindert TypeErrors + kaputte Timer)
    if (!Array.isArray(zones)) {
        throw new TypeError('runSequence: zones muss ein Array sein');
    }

    for (const zoneConfig of adjustedZones) {
        // Abort-Check vor jeder Zone
        if (signal?.aborted) {
            console.log(`⛔ Sequenz #${sequenceId} wurde abgebrochen`);
            summary.aborted = true;
            break;
        }

        const {zone_id, duration, original_duration, skipped, skip_reason} = zoneConfig;

        // Zone überspringen, wenn saisonale Anpassung dies vorschlägt
        if (skipped) {
            console.log(`⏭️ Zone ${zone_id} übersprungen: ${skip_reason}`);
            summary.zones.push({
                zone_id,
                duration: 0,
                original_duration,
                ok: false,
                skipped: true,
                error: skip_reason
            });
            summary.zonesSkipped++;
            continue;
        }

        console.log(`🚿 Zone ${zone_id}: ${duration} Min (Basis: ${original_duration} Min, Faktor: ${(seasonalFactor * 100).toFixed(0)}%)`);

        try {
            // Zone starten, warten, stoppen (alles in einem)
            await runZoneInSequence(
                zone_id,
                duration,
                {...context, sequence_id: sequenceId, seasonal_factor: seasonalFactor},
                {...context, sequence_id: sequenceId}
            );

            summary.zones.push({
                zone_id,
                duration,
                original_duration,
                ok: true
            });

            summary.zonesSucceeded++;

            // Pause zwischen Zonen
            await new Promise((resolve) => {
                const timeout = setTimeout(resolve, DELAYS.SEQUENCE_INTER_ZONE);
                // Abort-Handler: Timer cancellen
                if (signal) {
                    signal.addEventListener('abort', () => {
                        clearTimeout(timeout);
                        resolve();
                    });
                }
            });

        } catch (error) {
            // Wenn Abort-Signal, Zone stoppen
            if (signal?.aborted) {
                await stopZoneAndClearTimer(zone_id, {
                    trigger_type: 'sequence_abort',
                    trigger_source: 'manual_stop'
                }).catch(e => console.error(`⚠️ Fehler beim Stoppen von Zone ${zone_id}:`, e));
                break;
            }

            console.error(`❌ Fehler bei Zone ${zone_id}:`, error);
            summary.zones.push({
                zone_id,
                duration,
                original_duration,
                ok: false,
                error: error.message
            });

            summary.zonesFailed++;
        }
    }

    summary.finishedAt = new Date().toISOString();
    const status = summary.aborted
        ? `⛔ Sequenz abgebrochen`
        : `✅ Sequenz abgeschlossen: ${summary.zonesSucceeded} erfolgreich, ${summary.zonesFailed} fehlgeschlagen, ${summary.zonesSkipped} übersprungen`;
    console.log(status);

    return summary;
}

// Funktion zum Stoppen einer bestimmten Sequenz
function stopSequence(sequenceId) {
    const seq = activeSequences.get(sequenceId);
    if (seq) {
        console.log(`⛔ Stoppe Sequenz #${sequenceId}`);
        seq.controller.abort();
        return true;
    }
    return false;
}

// Funktion zum Stoppen aller Sequenzen
function stopAllSequences() {
    const count = activeSequences.size;
    if (count > 0) {
        console.log(`⛔ Stoppe alle ${count} laufenden Sequenzen`);
        activeSequences.forEach((seq, seqId) => {
            console.log(`  - Sequenz #${seqId}`);
            seq.controller.abort();
        });
        activeSequences.clear();
    }
    return count;
}

module.exports = {
    runSequence,
    stopSequence,
    stopAllSequences,
    activeSequences
};
