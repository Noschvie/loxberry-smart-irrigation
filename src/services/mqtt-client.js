// mqtt-client.js
// src/services/mqtt-client.js

let mqttClient = null;

function setMqttClient(client) {
    mqttClient = client || null;
}

function getMqttClient() {
    return mqttClient;
}

function isMqttConnected() {
    return mqttClient?.connected === true;
}

module.exports = {
    setMqttClient,
    getMqttClient,
    isMqttConnected
};