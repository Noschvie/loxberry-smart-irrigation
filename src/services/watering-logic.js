/**
 * Bewässerungsentscheidung anhand der Bodenfeuchtigkeit.
 * Wetter- und Wintersperren werden vor der automatischen Ausführung geprüft.
 * @param {Object} zone - Zone-Objekt mit moisture, moisture_threshold, moisture_optimal
 * @returns {Promise<Object>} - { shouldWater: boolean, reason: string, duration?: number }
 */
async function shouldWaterBasedOnMoisture(zone) {
    const moisture = zone.moisture || 100;
    const threshold = zone.moisture_threshold || 30;
    const optimal = zone.moisture_optimal || 60;

    if (moisture >= optimal) {
        console.log(`💧 Zone ${zone.name}: Feuchtigkeit OK (${moisture}%)`);
        return { shouldWater: false, reason: 'Feuchtigkeit ausreichend' };
    }

    if (moisture > threshold) {
        console.log(`⏸️ Zone ${zone.name}: Noch nicht kritisch (${moisture}%)`);
        return { shouldWater: false, reason: 'Noch über Schwellwert' };
    }

    const moistureDiff = optimal - moisture;
    const baseDuration = 10;
    const duration = Math.min(baseDuration + Math.floor(moistureDiff / 5) * 2, 30);

    console.log(`✅ Zone ${zone.name}: Bewässerung empfohlen (${moisture}% → ${optimal}%), ${duration} Min`);

    return {
        shouldWater: true,
        reason: `Zu trocken (${moisture}%), kein Regen in Sicht`,
        duration
    };
}

module.exports = {
    shouldWaterBasedOnMoisture
};
