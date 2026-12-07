#-
 - Tasmota PCF8575 I2C driver written in Berry
 - (C) 2023 Eduardo Stern <eduardostern@icloud.com>
 - Based on PCF8575 driver found in micropython-pcf8575
 - June 4 2023 - v1.4 2nd Refactor on bitmask change detection code 
 -#
# load("pcf8575.be")

import string

class PCF8575 : Driver
  var wire          #- if wire == nil then the module is not initialized -#
  var i2cAddress
  var value
  var lastvalue
  var outputValue

  # write aValue to the device
  def write(aBitMask)
    aBitMask = 0xFFFF - aBitMask

    self.wire._begin_transmission(self.i2cAddress)
    self.wire._write(aBitMask & 0x00FF) 
    self.wire._write(aBitMask >> 8)
    self.wire._end_transmission()
  end

  # PCF8575 aPort from 0-15
  def switchOff(aPort)
    self.write_gpio(aPort, 0)
  end

  # PCF8575 aPort from 0-15
  def switchOn(aPort)
    self.write_gpio(aPort, 1)
  end

  def init(i2cAddress)
    self.i2cAddress = i2cAddress
    self.value = nil
    self.lastvalue = nil
    self.outputValue = 0

    self.wire = tasmota.wire_scan(self.i2cAddress)

    if self.wire 
      print("I2C: PCF8575 detected on bus " + str(self.wire.bus))
    end

    # This allows the driver to remove the old version of itself, and then register the new instance.
    tasmota.remove_driver(global.pcf8575)
    global.pcf8575 = self
    tasmota.add_driver(global.pcf8575)

    self.write(0)

    var anArray = tasmota.get_power()
    print("anArray " + str(anArray ))
    # Channel 1 .. 12
    for i: 1..12
      if (anArray[i - 1])
        self.switchOn(16 - i)
      else
        # self.switchOff(i)
      end
    end
    # R 1 .. 2
    for i: 1..2
      if (anArray[i + 12 - 1])
        self.switchOn(4 - i)
      end
    end
  end

  #- returns a 16 bit mask of the ports (0 to 15) -#
  def read()
    if !self.wire return nil end

    var r = self.wire.read(self.i2cAddress, 0x00, 2)

    if r == nil return nil end

    r = 0xFFFF-r

    self.value = ((r & 0xFF00)>>8) | ((r & 0x00FF)<<8)

    if self.value != self.lastvalue
      if self.lastvalue == nil 
        self.lastvalue = 0xFFFF - self.value 
      end

      var msg = string.format("{\"PCF8575\":{\"value\":%i",self.value)
      for n:0..15
        if ((self.value & 0x01<<n) != (self.lastvalue & 0x01<<n)) 
          msg = msg + string.format(", \"P%i\":%i", n, (self.value & 0x01<<n)>>n) 
        end
      end
      msg = msg + "}}"

      self.lastvalue = self.value

      print(f"read dump {msg}")

      #- Required to trigger rules on data change -#
      # nosch tasmota.publish_result(msg, 'RESULT')
    end

    return self.value
  end

  # write aValue to the device
  def write_gpio(aPort, aValue)
    # self.read_all()

    # ensure we have only 0/1 as values
    aValue = (aValue ? 1 : 0)

    var aNewOutputValue = self._bit_set_to(self.outputValue, aPort, aValue)

    if aNewOutputValue != self.outputValue
      self.outputValue = aNewOutputValue
	  self.write(self.outputValue)
    end
  end

  #- trigger a read every second -#
  def every_second()
    if (!self.wire) return nil end

    # self.read()
  end

  #- display sensor value in the web UI -#
  def web_sensor()
    if (!self.wire) return nil end

  #-    var msg = string.format("{s}PCF8575 value{m}%i{e}"..
      "{s}PCF8575 P0{m}%i{e}{s}PCF8575 P1{m}%i{e}{s}PCF8575 P2{m}%i{e}{s}PCF8575 P3{m}%i{e}"..
      "{s}PCF8575 P4{m}%i{e}{s}PCF8575 P5{m}%i{e}{s}PCF8575 P6{m}%i{e}{s}PCF8575 P7{m}%i{e}"..
      "{s}PCF8575 P10{m}%i{e}{s}PCF8575 P11{m}%i{e}{s}PCF8575 P12{m}%i{e}{s}PCF8575 P13{m}%i{e}"..
      "{s}PCF8575 P14{m}%i{e}{s}PCF8575 P15{m}%i{e}{s}PCF8575 P16{m}%i{e}{s}PCF8575 P17{m}%i{e}",
      self.value,
      (self.value & 0x01)>>0,(self.value & 0x02)>>1,(self.value & 0x04)>>2,(self.value & 0x08)>>3,
      (self.value & 0x10)>>4,(self.value & 0x20)>>5,(self.value & 0x40)>>6,(self.value & 0x80)>>7,
      (self.value & 0x100)>>8,(self.value & 0x200)>>9,(self.value & 0x400)>>10,(self.value & 0x800)>>11,
      (self.value & 0x1000)>>12,(self.value & 0x2000)>>13,(self.value & 0x4000)>>14,(self.value & 0x8000)>>15
    )
  -#

    # tasmota.web_send_decimal(msg)
  end

  #- add sensor value to teleperiod -#
  def json_append()
    if (!self.wire) return nil end

  #-
    var msg = string.format(",\"PCF8575\":{\"value\":%i, \"P0\":%i"..
      ", \"P1\":%i, \"P2\":%i, \"P3\":%i, \"P4\":%i, \"P5\":%i, \"P6\":%i, \"P7\":%i"..
      ", \"P10\":%i, \"P11\":%i, \"P12\":%i, \"P13\":%i, \"P14\":%i, \"P15\":%i, \"P16\":%i, \"P17\":%i}",
      self.value,
      (self.value & 0x01)>>0,
      (self.value & 0x02)>>1,(self.value & 0x04)>>2,(self.value & 0x08)>>3,
      (self.value & 0x10)>>4,(self.value & 0x20)>>5,(self.value & 0x40)>>6,(self.value & 0x80)>>7,
      (self.value & 0x100)>>8,(self.value & 0x200)>>9,(self.value & 0x400)>>10,(self.value & 0x800)>>11,
      (self.value & 0x1000)>>12,(self.value & 0x2000)>>13,(self.value & 0x4000)>>14,(self.value & 0x8000)>>15
    )
  -#

    # tasmota.response_append(msg)
  end

  # inspired from https://stackoverflow.com/questions/47981/how-to-set-clear-and-toggle-a-single-bit
  # aValue: int value
  # aPort: bit to change, 0..15
  # aState: value 0/1
  static def _bit_set_to(aValue, aPort, aState)
    return (aValue & ~(1 << aPort)) | (aState << aPort)
  end

end

PCF8575(0x24)