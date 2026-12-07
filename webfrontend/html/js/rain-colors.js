// rain-colors.js

/**
 * Gemeinsame Funktion für Regenfarben
 * verwendet in: index.html (Mini) und rain-forecast.html (Detail)
 *
 * @param {number} precipitation - Niederschlag in mm/h
 * @param {boolean} isMini - Ob Mini-Version (etwas transparenter)
 * @returns {string} RGBA-Farbe
 */
function getRainColor(precipitation, isMini = false) {
    const opacity = isMini ? 0.8 : 1.0; // Mini-Version etwas transparenter

    if (precipitation === 0) {
        return isMini ? 'rgba(255,255,255,0.2)' : 'rgba(255,255,255,1)';
    }
    if (precipitation < 0.5) {
        return `rgba(173,216,230,${0.5 * opacity})`;
    }
    if (precipitation < 2) {
        return `rgba(135,206,250,${0.7 * opacity})`;
    }
    if (precipitation < 5) {
        return `rgba(100,149,237,${0.85 * opacity})`;
    }
    if (precipitation < 10) {
        return `rgba(65,105,225,${0.95 * opacity})`;
    }
    return `rgba(0,0,139,${1.0 * opacity})`;
}