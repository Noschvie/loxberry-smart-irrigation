const fs = require('fs');
const path = require('path');
const { DEFAULT_TIME_ZONE, LOG_LOCALE } = require('../config/constants');

const LOG_DIR = path.join(__dirname, '..', '..', 'logs');
const LOG_FILE = path.join(LOG_DIR, 'app.log');

/**
 * Initialisiert das Datei-Logging
 * Leitet stdout/stderr in Logfile
 */
function initFileLogging() {
    try {
        fs.mkdirSync(LOG_DIR, { recursive: true });
        const stream = fs.createWriteStream(LOG_FILE, { flags: 'a' });

        const effectiveTimeZone = DEFAULT_TIME_ZONE;
        const effectiveLocale = LOG_LOCALE;

        function formatTimestampInTimeZone(date) {
            const parts = new Intl.DateTimeFormat(effectiveLocale, {
                timeZone: effectiveTimeZone,
                year: 'numeric',
                month: '2-digit',
                day: '2-digit',
                hour: '2-digit',
                minute: '2-digit',
                second: '2-digit',
                hour12: false
            }).formatToParts(date);

            const pick = (type) => parts.find(p => p.type === type)?.value ?? '00';

            const yyyy = pick('year');
            const mm = pick('month');
            const dd = pick('day');
            const hh = pick('hour');
            const min = pick('minute');
            const ss = pick('second');
            const ms = String(date.getMilliseconds()).padStart(3, '0');

            return `${yyyy}-${mm}-${dd} ${hh}:${min}:${ss}.${ms}`;
        }

        const timestamp = () => formatTimestampInTimeZone(new Date());

        const origLog = console.log.bind(console);
        const origErr = console.error.bind(console);
        const origWarn = console.warn.bind(console);

        console.log = (...args) => {
            stream.write(`[${timestamp()}] INFO  ${args.join(' ')}\n`);
            origLog(...args);
        };
        console.error = (...args) => {
            stream.write(`[${timestamp()}] ERROR ${args.join(' ')}\n`);
            origErr(...args);
        };
        console.warn = (...args) => {
            stream.write(`[${timestamp()}] WARN  ${args.join(' ')}\n`);
            origWarn(...args);
        };

        origLog(`📝 File logging aktiv: ${LOG_FILE}`);
    } catch (e) {
        console.error('⚠️ File logging konnte nicht initialisiert werden:', e.message);
    }
}

module.exports = {
    initFileLogging,
    LOG_FILE,
    LOG_DIR
};
