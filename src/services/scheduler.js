const cron = require('node-cron');
const { DEFAULT_TIME_ZONE, DB_SETTINGS_KEYS } = require('../config/constants');
const {
    getAllEnabledSchedules,
    getSequenceById,
    getSettingValue,
    getZonesWithMoisture
} = require('../database/queries');
const { shouldSkipWateringDueToWeather } = require('./weather');
const { isWinterLockEnabled } = require('./winter-lock');
const { runSequence } = require('./sequences');
const { shouldWaterBasedOnMoisture } = require('./watering-logic');

const activeCrons = new Map();
let dailyCheckCron = null;
let runtimeFunctions = {};

/**
 * Setzt externe Funktionen für den Scheduler
 */
function setDependencies(functions) {
    runtimeFunctions = functions;
}

/**
 * Lädt alle aktiven Zeitpläne aus der DB und registriert sie
 */
async function loadScheduleCrons() {
    console.log('🕐 Lade Zeitpläne...');

    try {
        const schedules = await getAllEnabledSchedules();

        schedules.forEach(schedule => {
            registerScheduleCron(schedule);
        });

        console.log(`✅ ${schedules.length} aktive Zeitpläne geladen`);
    } catch (err) {
        console.error('Fehler beim Laden der Zeitpläne:', err);
    }
}

/**
 * Registriert einen einzelnen Zeitplan als Cron-Job
 */
function registerScheduleCron(schedule) {
    const cronKey = `schedule_${schedule.id}`;

    if (activeCrons.has(cronKey)) {
        activeCrons.get(cronKey).stop();
        activeCrons.delete(cronKey);
    }

    const [hours, minutes] = schedule.time.split(':');
    const days = JSON.parse(schedule.days).join(',');
    const cronPattern = `${minutes} ${hours} * * ${days}`;

    console.log(`📅 Registriere Zeitplan #${schedule.id}: ${cronPattern}`);

    const job = cron.schedule(cronPattern, async () => {
        console.log(`⏰ Zeitplan #${schedule.id} ausgelöst um ${new Date().toLocaleString('de-DE')}`);

        try {
            const sequence = await getSequenceById(schedule.sequence_id);
            if (!sequence) {
                console.error('Sequenz nicht gefunden:', schedule.sequence_id);
                return;
            }

            const zones = JSON.parse(sequence.zones);
            if (await isWinterLockEnabled()) {
                console.log(`⏸️ Zeitplan #${schedule.id} wegen aktiver Wintersperre übersprungen`);
                return;
            }
            if (await shouldSkipWateringDueToWeather()) {
                console.log(`⏸️ Zeitplan #${schedule.id} übersprungen wegen Wetter`);
                return;
            }
            console.log(`▶️ Zeitplan #${schedule.id} startet Sequenz "${sequence.name}" (#${sequence.id})`);
            console.log(`▶️ Zeitplan #${schedule.id} startet Sequenz "${sequence.name}" (#${sequence.id})`);
            await runSequence(zones, sequence.id);
        } catch (err) {
            console.error(`❌ Fehler beim Ausführen von Zeitplan #${schedule.id}:`, err);
        }
    }, {
        timezone: DEFAULT_TIME_ZONE
    });

    activeCrons.set(cronKey, job);
}

/**
 * Lädt alle Cron-Jobs neu
 */
function reloadAllCronJobs() {
    console.log('🔄 Lade alle Cron-Jobs neu...');

    activeCrons.forEach(job => job.stop());
    activeCrons.clear();

    loadScheduleCrons();
}

/**
 * Plant die tägliche Bewässerungsprüfung
 */
async function scheduleDailyCheck() {
    try {
        const enabled = await getSettingValue(DB_SETTINGS_KEYS.DAILY_CHECK_ENABLED, '0');

        if (enabled !== '1') {
            console.log('⏰ Tägliche Bewässerungsprüfung deaktiviert');
            if (dailyCheckCron) {
                dailyCheckCron.stop();
                dailyCheckCron = null;
            }
            return;
        }

        const checkTime = await getSettingValue(DB_SETTINGS_KEYS.DAILY_CHECK_TIME, '04:00');
        const [hour, minute] = checkTime.split(':');

        if (dailyCheckCron) {
            dailyCheckCron.stop();
        }

        dailyCheckCron = cron.schedule(`${minute} ${hour} * * *`,
            runtimeFunctions.dailyIrrigationCheck || (() => {})
        );
        console.log(`⏰ Tägliche Bewässerungsprüfung geplant für ${checkTime} Uhr`);
    } catch (err) {
        console.error('Fehler beim Konfigurieren der täglichen Prüfung:', err);
    }
}

/**
 * Registriert den Wetter-Update-Cron (20 Minuten Intervall)
 */
function registerWeatherUpdateCron(updateWeatherFn) {
    return cron.schedule('*/20 * * * *', async () => {
        try {
            await updateWeatherFn();
        } catch (error) {
            console.error('❌ Fehler bei der geplanten Wetter-Aktualisierung:', error.message);
        }
    }, {
        timezone: DEFAULT_TIME_ZONE
    });
}

/**
 * Registriert den Auto-Watering-Cron (6 Stunden Intervall)
 */
function registerAutoWateringCron() {
    return cron.schedule('0 */6 * * *', async () => {
        console.log('🤖 Prüfe automatische Bewässerung...');

        try {
            const zones = await getZonesWithMoisture();

            for (const zone of zones) {
                if (!zone.auto_water_enabled) continue;

                const decision = await shouldWaterBasedOnMoisture(zone);

                if (decision.shouldWater) {
                    if (await isWinterLockEnabled()) {
                        console.log(`⏸️ Automatische Bewässerung Zone ${zone.id} wegen aktiver Wintersperre übersprungen`);
                        continue;
                    }
                    if (await shouldSkipWateringDueToWeather()) {
                        console.log(`⏸️ Automatische Bewässerung Zone ${zone.id} wegen Wetter übersprungen`);
                        continue;
                    }

                    console.log(`💧 Starte Zone ${zone.name}: ${decision.reason}`);

                    try {
                        if (runtimeFunctions.runZoneForMinutes) {
                            await runtimeFunctions.runZoneForMinutes(
                                zone.id,
                                decision.duration,
                                { trigger_type: 'auto_water', trigger_source: 'moisture_based' },
                                { trigger_type: 'auto_water', trigger_source: 'moisture_based' }
                            );
                        }
                    } catch (e) {
                        console.error(`❌ Auto-Watering fehlgeschlagen (Zone ${zone.id}):`, e);
                    }
                }
            }
        } catch (err) {
            console.error('Fehler bei automatischer Bewässerung:', err);
        }
    }, {
        timezone: DEFAULT_TIME_ZONE
    });
}

/**
 * Stoppt alle aktiven Crons
 */
function stopAllCrons() {
    activeCrons.forEach(job => job.stop());
    activeCrons.clear();

    if (dailyCheckCron) {
        dailyCheckCron.stop();
        dailyCheckCron = null;
    }
}

/**
 * Gibt die aktiven Crons zurück
 */
function getActiveCrons() {
    return activeCrons;
}

module.exports = {
    loadScheduleCrons,
    registerScheduleCron,
    reloadAllCronJobs,
    scheduleDailyCheck,
    registerWeatherUpdateCron,
    registerAutoWateringCron,
    stopAllCrons,
    getActiveCrons,
    setDependencies,
};
