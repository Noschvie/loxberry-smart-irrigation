const request = require('supertest');

describe('Tasmota Integration Tests', () => {
    // Diese Tests laufen gegen den echten Server Container
    const BASE_URL = process.env.TEST_API_URL || 'http://api-server-test:3000';

    it('should connect to MQTT broker', async () => {
        const response = await request(BASE_URL)
            .get('/api/mqtt/status')
            .expect(200);

        expect(response.body).toHaveProperty('connected', true);
    });

    it('should publish to Tasmota device', async () => {
        const response = await request(BASE_URL)
            .post('/api/tasmota/command')
            .send({
                topic: 'test_device',
                command: 'POWER',
                payload: 'ON'
            })
            .expect(200);

        expect(response.body).toHaveProperty('success', true);
    });
});