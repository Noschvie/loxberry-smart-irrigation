#-
 Analog A0 and A1
 -#

# load("ads1115data.be")

import json
import string
import mqtt

class ADS1115Data : Driver
  var wire              #- if wire == nil then the module is not initialized -#
  var i2cAddress
  var convert_to_mV
  var convert_to_mA
  var inputSwitchState
  var inputValue
  var triggerRefresh

  def recalcPercentValue(aValue)
    # aCalc between 4mA and 20mA
    # 4
    var minInput = 6375
    # 20
    var maxInput = 31860
    var minOutput = 0
    var maxOutput = 100

    # ((aValue - minInput) / (maxInput - minInput)) * (maxOutput - minOutput) + minOutput;

    var aResult = tasmota.scale_uint(aValue, minInput, maxInput, minOutput, maxOutput)

    return aResult
  end

  def recalcValue_mV(aValue)
    # Calculate value in millivolts
    var adc_mv = 6.144 * aValue / 32767

    return adc_mv
  end

  def recalcValue_mA(aValue)
    # aCalc between 4mA and 20mA
    # 4
    var minInput = 6375
    # 20
    var maxInput = 31860
    var minOutput = 40
    var maxOutput = 200

    # ((aValue - minInput) / (maxInput - minInput)) * (maxOutput - minOutput) + minOutput;

    # tasmota.scale_uint(12000, 6375, 31860, 40, 200)

    var aResult = tasmota.scale_uint(aValue, minInput, maxInput, minOutput, maxOutput) / 10.0

    return aResult
  end

  def onAnalogUpdated(aChannelNumber, aValue)
    self.inputValue    [aChannelNumber] = self.recalcPercentValue(aValue)

    self.convert_to_mV [aChannelNumber] = self.recalcValue_mV(aValue)
    self.convert_to_mA [aChannelNumber] = self.recalcValue_mA(aValue)

    # print(string.format("Analog A0 calc %d", self.inputValue[aChannelNumber]))

    if (self.triggerRefresh[aChannelNumber])
      tasmota.cmd("teleperiod")
    end
    self.triggerRefresh[aChannelNumber] = false
  end

  def onAnalogA0Updated(aValue)
    # print(string.format("Analog A0 updated %d", aValue))

    self.onAnalogUpdated(0, aValue)
  end

  def onAnalogA1Updated(aValue)
    # print(string.format("Analog A1 updated %d", aValue))

    self.onAnalogUpdated(1, aValue)
  end

  def onAnalogA2Updated(aValue)
    self.convert_to_mV [2] = self.recalcValue_mV(aValue)
    self.convert_to_mA [2] = self.recalcValue_mA(aValue)
  end

  def onAnalogA3Updated(aValue)
    self.convert_to_mV [3] = self.recalcValue_mV(aValue)
    self.convert_to_mA [3] = self.recalcValue_mA(aValue)
  end

  def init(i2cAddress)
    self.i2cAddress = i2cAddress
    self.wire = tasmota.wire_scan(self.i2cAddress)

    if self.wire 
      print("I2C: ADS1115 detected on bus " + str(self.wire.bus))
    end

    # This allows the driver to remove the old version of itself, and then register the new instance.
    tasmota.remove_driver(global.ads1115data)
    global.ads1115data = self
    tasmota.add_driver(global.ads1115data)

    # Analog, ADS1115
    self.convert_to_mV = [0, 0, 0, 0]
    self.convert_to_mA = [0, 0, 0, 0]
    self.inputSwitchState = [true, true]
    self.inputValue = [0, 0]
    self.triggerRefresh = [false, false]
    tasmota.add_rule("ADS1115#A0", / value -> self.onAnalogA0Updated(value))
    tasmota.add_rule("ADS1115#A1", / value -> self.onAnalogA1Updated(value))
    tasmota.add_rule("ADS1115#A2", / value -> self.onAnalogA2Updated(value))
    tasmota.add_rule("ADS1115#A3", / value -> self.onAnalogA3Updated(value))
  end

  def getAnalogValues()
    var msg = string.format(",\"CALCULATE\":{\"A0\":%i,\"A1\":%i}", self.inputValue[0], self.inputValue[1])
    return msg
  end

  #- trigger a read every minute -#
  def onMinute()
    # mqtt.publish("stat/DVES_1A83D0/result","123")
    var msg = string.format(",\"CALCULATE\":{\"A0\":%i,\"A1\":%i}", self.inputValue[0], self.inputValue[1])
    print(string.format("onMinute %s", msg))

    mqtt.publish("tele/tasmota_5E7444/Analog", msg)
  end

  #- trigger a read every second -#
  def every_second()
    if !self.wire return nil end
  end

  def setAnalogRefresh(aChannelNumber, aBoolean)
    self.triggerRefresh[aChannelNumber - 1] = aBoolean
  end

  ## Analog Input 1 and 2
  def switchAnalogOn(aChannelNumber)
    if (aChannelNumber < 1)
      return
    end
    if (aChannelNumber > 2)
      return
    end
    self.inputSwitchState[aChannelNumber - 1] = true

    self.setAnalogRefresh(aChannelNumber, true)
  end

  def switchAnalogOff(aChannelNumber)
    if (aChannelNumber < 1)
      return
    end
    if (aChannelNumber > 2)
      return
    end

    self.inputSwitchState[aChannelNumber - 1] = false
    self.inputValue[aChannelNumber - 1] = 0

    self.setAnalogRefresh(aChannelNumber, true)
  end

  def web_sensor()
    if !self.wire return nil end

    var msg = string.format(
      "{s}ADC1115 Analog0 mA{m}%.2f mA{e}"..
      "{s}ADC1115 Analog1 mA{m}%.2f mA{e}"..
      "{s}ADC1115 Analog2 mA{m}%.2f mA{e}"..
      "{s}ADC1115 Analog3 mA{m}%.2f mA{e}",
      self.convert_to_mA[0], self.convert_to_mA[1], self.convert_to_mA[2], self.convert_to_mA[3])

    tasmota.web_send_decimal(msg)

    #-
    msg = string.format(
      "{s}ADC1115 Analog0 mV{m}%.2f V{e}"..
      "{s}ADC1115 Analog1 mV{m}%.2f V{e}"..
      "{s}ADC1115 Analog2 mV{m}%.2f V{e}"..
      "{s}ADC1115 Analog3 mV{m}%.2f V{e}",
      self.convert_to_mV[0], self.convert_to_mV[1], self.convert_to_mV[2], self.convert_to_mV[3])

    tasmota.web_send_decimal(msg)
    -#
  end

  def json_append()
    if !self.wire return nil end

    var msg = string.format(
      ",\"ADS1115Percent\":{\"A0\":%.2f,\"A1\":%.2f,\"A2\":%.2f,\"A3\":%.2f}",
      self.inputValue[0], self.inputValue[1], 0, 0)

    tasmota.response_append(msg)

    #-
    msg = string.format(
      ",\"ADS1115Volt\":{\"A0\":%.2f,\"A1\":%.2f,\"A2\":%.2f,\"A3\":%.2f}",
      self.convert_to_mV[0], self.convert_to_mV[1], self.convert_to_mV[2], self.convert_to_mV[3])

    tasmota.response_append(msg)

    msg = string.format(
      ",\"ADS1115Ampere\":{\"A0\":%.2f,\"A1\":%.2f,\"A2\":%.2f,\"A3\":%.2f}",
      self.convert_to_mA[0], self.convert_to_mA[1], self.convert_to_mA[2], self.convert_to_mA[3])

    tasmota.response_append(msg)
    -#
  end

end

# Analog, TELE-ADS1115#A0
tasmota.remove_rule("ADS1115#A0")
tasmota.remove_rule("ADS1115#A1")
tasmota.remove_rule("ADS1115#A2")
tasmota.remove_rule("ADS1115#A3")

def myMqttHandlerForAnalog(topic, idx, payload_s, payload_b)
  var aBoolean = nil
  if (payload_s == "true")
    aBoolean = true
  end
  if (payload_s == "false")
    aBoolean = false
  end

  if (aBoolean == nil)
    return true
  end

  var aChannelNumber = nil
  if (string.endswith(topic, "Power15", true))
    aChannelNumber = 1
  end
  if (string.endswith(topic, "Power16", true))
    aChannelNumber = 2
  end

  if (aChannelNumber == nil)
    return true
  end

  if (aBoolean)
    global.ads1115data.switchAnalogOn(aChannelNumber)
  else
    global.ads1115data.switchAnalogOff(aChannelNumber)
  end
  tasmota.set_power(13 + aChannelNumber, aBoolean)

  # trigger teleperiod
  global.ads1115data.setAnalogRefresh(aChannelNumber, true)

  return true
end


# ADS1115 Interface

# 15 .. 16 (Analog Input 1 und 2)
mqtt.subscribe("cmnd/tasmota_5E7444/Power15", myMqttHandlerForAnalog)
mqtt.subscribe("cmnd/tasmota_5E7444/Power16", myMqttHandlerForAnalog)

var aResponse = tasmota.cmd("Sensor12 S2");
print(aResponse);


ADS1115Data(0x49)