# LED Ring Status Anzeige für 12 Bewässerungsventile
# Autor: Berry Script für Tasmota
# Hardware: WS2812B 12-LED Ring

# autoexec.be
# load("IrrigationLEDStatus.be")

#-
Verhalten:
.) MQTT disconnected → alle LEDs rot
.) MQTT connected + mind. 1 Ventil aktiv → LEDs zeigen Status (grün/aus)
.) MQTT connected + alle Ventile aus → Idle-Animation

Eine LED leuchtet 1 Sekunde gelb
30 Sekunden Pause
Nächste LED (reihum)

Zeitablauf im Idle-Modus:
LED 1: 1s gelb → 30s Pause
LED 2: 1s gelb → 30s Pause
LED 3: 1s gelb → 30s Pause
...
LED 12: 1s gelb → 30s Pause
→ wieder von vorne
-#

import string
import mqtt
import json
import re

class IrrigationLEDStatus
    var strip
    var num_leds
    var valve_states
    var deviceTopic
    var idle_mode
    var idle_led_index
    var idle_timer_running

    def init()
        self.deviceTopic = tasmota.cmd('Status',true)['Status']['Topic']
        # GardenControl
        self.deviceTopic = "tasmota_5E7444"
        self.num_leds = 12
        self.valve_states = {}
        self.idle_mode = false
        self.idle_led_index = 1
        self.idle_timer_running = false

        # Initialisiere valve_states Array mit false
        for i:1..self.num_leds
            self.valve_states[i] = false
        end

        # LED Strip initialisieren (GPIO Pin anpassen!)
        self.strip = Leds(self.num_leds, gpio.pin(gpio.WS2812, 0))

        # Initiale Anzeige: alle rot (keine MQTT Verbindung)
        self.show_no_mqtt()

        # MQTT Event Handler
        tasmota.remove_rule("Mqtt#Connected")
        tasmota.remove_rule("Mqtt#Disconnected")

        if ( mqtt.connected() )
          self.onMqttConnected()
        else
          self.onMqttDisconnected()
        end

        # MQTT Event Handler registrieren
        tasmota.add_rule("Mqtt#Connected", /-> self.onMqttConnected())
        tasmota.add_rule("Mqtt#Disconnected", /-> self.onMqttDisconnected())

        var aFullTopicName
        for i:1..12
            aFullTopicName = string.format('stat/%s/POWER%d', self.deviceTopic, i)
            mqtt.subscribe(aFullTopicName, / topic, idx, data, databytes -> self.myMqttHandler(topic, idx, data, databytes))
        end
        print("LED Status Anzeige initialisiert")
    end

    def onMqttConnected()
        print("onMqttConnected")
        self.update_all_leds()
    end
    
    def onMqttDisconnected()
        print("onMqttDisconnected")
        self.show_no_mqtt()
    end

    def myMqttHandler(topic, idx, payload_s, databytes)
      # topic: stat/tasmota_5E7444/POWER1 , idx: 0  and payload: ON
      # topic: stat/tasmota_5E7444/POWER1 , idx: 0  and payload: OFF
      print("myMqttHandler with topic:", topic, ", idx:", idx, ", payload:", payload_s)

      var aBoolean = nil
      if (payload_s == "ON")
        aBoolean = true
      end
      if (payload_s == "OFF")
        aBoolean = false
      end

      if (aBoolean == nil)
        return true
      end

      var topic_lower = string.tolower(topic)
      var match = re.search("power([0-9]+)", topic_lower)
      if ( match )
        var aChannelNumber = int(match[1])
        # Range-Check für 1-12
        if ( aChannelNumber > 0 && aChannelNumber <= self.num_leds )
          self.updateChannel(aChannelNumber, aBoolean)
        end
      end

      return true
    end

    def show_no_mqtt()
        # Alle LEDs rot bei fehlender MQTT Verbindung
        for aChannelNumber:1..self.num_leds
            # Rot
            self.strip.set_pixel_color(aChannelNumber-1, 0xFF0000)
        end
        self.strip.show()
    end

    def updateChannel(aChannelNumber, aBoolean)
      # Aktualisiere einzelnes Ventil
      print("updateChannel aChannelNumber:", aChannelNumber, ", aBoolean:", aBoolean)
      if ( aChannelNumber > 0 && aChannelNumber <= self.num_leds )
        self.valve_states[aChannelNumber] = aBoolean
        if ( mqtt.connected() )
            self.check_idle_mode()
            self.update_all_leds()
        end
      end
    end

    def check_idle_mode()
        # Prüfe, ob alle Ventile geschlossen sind
        var any_active = false
        for aChannelNumber:1..self.num_leds
            if ( self.valve_states[aChannelNumber] )
                any_active = true
                break
            end
        end

        if ( !any_active && mqtt.connected() )
            # Alle Ventile aus → Idle-Modus starten
            if ( !self.idle_mode )
                self.idle_mode = true
                self.idle_led_index = 1
                self.start_idle_animation()
            end
        else
            # Mindestens ein Ventil an → Idle-Modus beenden
            self.idle_mode = false
            self.idle_timer_running = false
        end
    end

    def start_idle_animation()
        if ( !self.idle_mode ) return end

        # print("start_idle_animation idle_led_index:", self.idle_led_index)
        # Alle LEDs aus
        for aChannelNumber:1..self.num_leds
            self.strip.set_pixel_color(aChannelNumber-1, 0x000000)
        end
        self.strip.show()

        # Aktuelle LED gelb
        self.strip.set_pixel_color(self.idle_led_index-1, 0xFFFF00)  # Gelb
        self.strip.show()

        # Nach 1 Sekunde LED ausschalten
        tasmota.set_timer(1000, /-> self.idle_led_off())
    end

    def idle_led_off()
        if !self.idle_mode return end

        # print("idle_led_off off idle_led_index:", self.idle_led_index)
        # LED ausschalten
        self.strip.set_pixel_color(self.idle_led_index-1, 0x000000)
        self.strip.show()

        # Nächste LED vorbereiten
        self.idle_led_index = (self.idle_led_index % self.num_leds) + 1
        # print("idle_led_off nxt idle_led_index:", self.idle_led_index)

        # Nach 10 Sekunden nächste LED
        tasmota.set_timer(10000, /-> self.start_idle_animation())
    end

    def update_all_leds()
        # Prüfe zuerst ob Idle-Modus aktiv werden sollte
        self.check_idle_mode()

        # Wenn Idle-Modus, nicht überschreiben
        if self.idle_mode return end

        # Aktualisiere alle LEDs basierend auf Ventil-Status
        for aChannelNumber:1..self.num_leds
            # print("update_all_leds aChannelNumber:", aChannelNumber, ", valve_states[i]:", ( self.valve_states[aChannelNumber] ))

            if self.valve_states[aChannelNumber]
                # Grün = Ventil offen
                self.strip.set_pixel_color(aChannelNumber-1, 0x00FF00)
            else
                # Aus = Ventil geschlossen
                self.strip.set_pixel_color(aChannelNumber-1, 0x000000)
            end
        end
        self.strip.show()
    end

    # Optional: Manuelle Status-Abfrage beim Start
    def refresh_states()
        for aChannelNumber:1..12
            # var state = tasmota.get_power()[aChannelNumber-1]
            # self.valve_states[aChannelNumber-1] = state
        end
        self.check_idle_mode()
        self.update_all_leds()
    end
end

# Instanz erstellen und starten
var led_status = IrrigationLEDStatus()

# Optional: Nach 2 Sekunden Status aktualisieren (nach Tasmota Boot)
# tasmota.set_timer(2000, /-> led_status.refresh_states())
