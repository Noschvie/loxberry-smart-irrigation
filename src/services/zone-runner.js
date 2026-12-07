// zone-runner.js
// Zentraler Helper: Zone starten und automatisch nach X Minuten stoppen

const { controlZone } = require('./zone-control');
const { activeTimers } = require('./timers');
const { isWinterLockEnabled } = require('./winter-lock');

function toPositiveInt(value, fallback) {
    const n = Number.parseInt(value, 10);
    return Number.isInteger(n) && n > 0 ? n : fallback;
}

// Für manuelle Einzelläufe: startet Zone + setzt Auto-Stop-Timer
async function runZoneForMinutes(zoneId, minutes, contextStart = {}, contextStop = {}) {
    const duration = Number(minutes);
    if (!Number.isFinite(duration) || duration <= 0) {
        throw new Error(`runZoneForMinutes: Ungültige Dauer: ${minutes}`);
    }
    if (await isWinterLockEnabled()) {
        throw new Error('Wintersperre aktiv');
    }

    // Starten (wirft, wenn z.B. andere Zone aktiv ist)
    await controlZone(zoneId, true, { ...contextStart, duration });

    // Falls bereits ein Timer existiert: ersetzen
    if (activeTimers.has(zoneId)) {
        clearTimeout(activeTimers.get(zoneId));
        activeTimers.delete(zoneId);
    }

    const ms = duration * 60 * 1000;

    const timer = setTimeout(() => {
        (async () => {
            try {
                await controlZone(zoneId, false, contextStop);
            } catch (e) {
                console.error(`❌ Auto-Stop fehlgeschlagen für Zone ${zoneId}:`, e);
            } finally {
                activeTimers.delete(zoneId);
            }
        })();
    }, ms);

    activeTimers.set(zoneId, timer);

    return { zoneId, duration };
}

// Für Sequenzen: startet Zone und wartet synchron die gewünschte Dauer
async function runZoneInSequence(zoneId, minutes, contextStart = {}, contextStop = {}) {
    const duration = Number(minutes);
    if (!Number.isFinite(duration) || duration <= 0) {
        throw new Error(`runZoneInSequence: Ungültige Dauer: ${minutes}`);
    }
    if (await isWinterLockEnabled()) {
        throw new Error('Wintersperre aktiv');
    }

    // Zone starten
    await controlZone(zoneId, true, { ...contextStart, duration });

    // Warten (die Sequenz blockiert hier)
    await new Promise(resolve => setTimeout(resolve, duration * 60 * 1000));

    // Zone stoppen
    await controlZone(zoneId, false, contextStop);

    return { zoneId, duration };
}

async function stopZoneAndClearTimer(zoneId, contextStop = {}) {
    if (activeTimers.has(zoneId)) {
        clearTimeout(activeTimers.get(zoneId));
        activeTimers.delete(zoneId);
    }
    await controlZone(zoneId, false, contextStop);
}

async function stopAllZonesAndClearTimers(getActiveZoneIdsFn, contextStop = {}) {
    // Timer stoppen
    activeTimers.forEach((t) => clearTimeout(t));
    activeTimers.clear();

    // Zonen stoppen (IDs kommen aus DB-Query des Callers)
    const zoneIds = await getActiveZoneIdsFn();
    for (const id of zoneIds) {
        await controlZone(id, false, contextStop);
    }

    return zoneIds.length;
}

module.exports = {
    runZoneForMinutes,
    runZoneInSequence,
    stopZoneAndClearTimer,
    stopAllZonesAndClearTimers,
    toPositiveInt
};