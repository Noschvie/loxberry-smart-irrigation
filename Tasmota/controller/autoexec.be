#-  curl -F "file=@channel.be" http://192.168.7.214/ufsu
 -#

# Berry autoexec.be

print("(1)" + tasmota.time_str(tasmota.rtc('local')))

load("ads1115data.be")

load("pcf8575.be")

# load("channel.be")

# load("cgprogram.be")

tasmota.add_rule('System#Boot', / -> print("(2)" + tasmota.time_str(tasmota.rtc('local'))))

print("(3)" + tasmota.time_str(tasmota.rtc('local')))
