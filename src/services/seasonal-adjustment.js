// seasonal-adjustment.js
// Feature: Saisonale Anpassung der Bewässerungsdauer

const {
    getSeasonalFactorForCurrentMonth,
    getAllSeasonalFactors: getAllSeasonalFactorsQuery,
    setSeasonalFactor: dbSetSeasonalFactor
} = require('../database/queries');

const DEFAULT_SEASONAL_FACTOR = 1.0;
// Mindestens 2 Minuten, sonst überspringen
const MIN_ADJUSTED_DURATION = 2;
// Bei Faktor < 10% überspringen
const SKIP_IRRIGATION_THRESHOLD = 0.1;

/**
 * Formatiert einen Faktor als Prozentwert
 * @param {number} factor - Faktor (0.0-1.0)
 * @returns {string} Formatierter Prozentwert
 */
function formatFactorAsPercentage(factor) {
    return (factor * 100).toFixed(0);
}

/**
 * Holt den saisonalen Faktor für den aktuellen Monat
 * @returns {Promise<number>} Faktor zwischen 0.0 und 1.0
 */
async function getSeasonalFactor() {
    try {
        return await getSeasonalFactorForCurrentMonth();
    } catch (err) {
        console.error('❌ Fehler beim Laden des saisonalen Faktors:', err);
        return DEFAULT_SEASONAL_FACTOR;
    }
}

/**
 * Passt eine Bewässerungsdauer saisonal an
 * @param {number} baseDuration - Basis-Dauer in Minuten
 * @returns {Promise<{adjusted: number, base: number, factor: number, month: number}>}
 */
async function adjustDurationForSeason(baseDuration) {
    const factor = await getSeasonalFactor();
    const currentMonth = new Date().getMonth() + 1;
    const adjustedDuration = Math.round(baseDuration * factor);

    return {
        base: baseDuration,
        factor: factor,
        adjusted: Math.max(1, adjustedDuration), // Minimum 1 Minute
        month: currentMonth
    };
}

function validateMonth(month) {
    if (month < 1 || month > 12) {
        throw new Error('Monat muss zwischen 1 und 12 liegen');
    }
}

function validateSeasonalFactor(factor) {
    if (factor < 0 || factor > 1.0) {
        throw new Error('Faktor muss zwischen 0.0 und 1.0 liegen');
    }
}

/**
 * Setzt den saisonalen Faktor für einen Monat
 * @param {number} month - Monat (1-12)
 * @param {number} factor - Faktor (0.0-1.0)
 * @param {string} description - Optionale Beschreibung
 * @returns {Promise<void>}
 */
async function setSeasonalFactor(month, factor, description = null) {
    validateMonth(month);
    validateSeasonalFactor(factor);

    await dbSetSeasonalFactor(month, factor, description);
    console.log(`✅ Saisonaler Faktor für Monat ${month} auf ${formatFactorAsPercentage(factor)}% gesetzt`);
}

/**
 * Holt alle saisonalen Faktoren
 * @returns {Promise<Array>}
 */
async function getAllSeasonalFactors() {
    return getAllSeasonalFactorsQuery();
}

/**
 * Passt die Bewässerungsdauer eines Sequenz-Arrays an die Jahreszeit an
 * @param {Array<{zone_id: number, duration: number}>} zones - Zonen-Array
 * @returns {Promise<Array<{zone_id: number, duration: number, original_duration: number, skipped?: boolean}>>}
 */
async function adjustSequenceForSeason(zones) {
    const factor = await getSeasonalFactor();

    return zones.map(z => {
        const originalDuration = z.duration;
        const adjustedDuration = Math.max(1, Math.round(originalDuration * factor));

        // Wenn Faktor zu niedrig (< 10%), Zone überspringen
        if (factor < SKIP_IRRIGATION_THRESHOLD) {
            return {
                zone_id: z.zone_id,
                duration: 0,
                original_duration: originalDuration,
                skipped: true,
                skip_reason: `Saisonaler Faktor zu niedrig (${(factor * 100).toFixed(0)}%)`
            };
        }

        // Wenn angepasste Dauer unter Minimum, dann Zone überspringt
        if (adjustedDuration < MIN_ADJUSTED_DURATION) {
            return {
                zone_id: z.zone_id,
                duration: 0,
                original_duration: originalDuration,
                skipped: true,
                skip_reason: `Dauer zu kurz (${adjustedDuration} Min < ${MIN_ADJUSTED_DURATION} Min)`
            };
        }

        return {
            zone_id: z.zone_id,
            duration: adjustedDuration,
            original_duration: originalDuration,
            skipped: false
        };
    });
}

module.exports = {
    getSeasonalFactor,
    adjustDurationForSeason,
    setSeasonalFactor,
    getAllSeasonalFactors,
    adjustSequenceForSeason
};
