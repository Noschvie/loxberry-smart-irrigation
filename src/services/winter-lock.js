const { isWinterModeEnabled: isDatabaseWinterModeEnabled } = require('../database/queries');

async function isWinterLockEnabled() {
    return isDatabaseWinterModeEnabled();
}

module.exports = { isWinterLockEnabled };
