#!/bin/zsh
# Compiles both sketches for this computer with stand-ins (stubs/), in every variant. Output folder: $1
set -e
cd ${0:A:h}; O=${1:?folder}; rm -f $O/host_*(N)
c() { local out=$1 dir=$2; shift 2; clang++ -std=c++17 -Wall -Wno-deprecated-declarations -Wno-unused-function -Istubs -I../$dir -DSKETCH="\"../$dir/$dir.ino\"" -x c++ "$@" host.cpp -o $O/$out }
c host_arduino metropult_arduino &
c host_due metropult_arduino -DARDUINO_ARCH_SAM &
sed "s/MATRIX_ROWS\[\] = {}/MATRIX_ROWS[] = {60, 61}/;s/MATRIX_COLS\[\] = {}/MATRIX_COLS[] = {62, 63, 64}/" ../metropult_arduino/metropult_arduino.ino > $O/matrix.ino
clang++ -std=c++17 -Wall -Wno-deprecated-declarations -Wno-unused-function -Istubs -I../metropult_arduino -DSKETCH="\"$O/matrix.ino\"" -x c++ host.cpp -o $O/host_matrix &
sed 's/WIFI_NAME = ""/WIFI_NAME = "test"/' ../metropult_esp32/metropult_esp32.ino > $O/esp32_wifi.ino
clang++ -std=c++17 -Wall -Wno-deprecated-declarations -Istubs -I../metropult_esp32 -DESP -DSKETCH="\"$O/esp32_wifi.ino\"" host.cpp -o $O/host_esp32 &
c host_esp32_core2 metropult_esp32 -DESP -DESP_ARDUINO_VERSION_MAJOR=2 &
for d in arduino esp32; do
  sed 's/HID_KEYS 0/HID_KEYS 1/' ../metropult_$d/metropult_$d.ino > $O/${d}_hid.ino
  x=(); [[ $d == esp32 ]] && x=(-DESP)
  clang++ -std=c++17 -Wall -Wno-deprecated-declarations -Istubs -I../metropult_$d $x -DSKETCH="\"$O/${d}_hid.ino\"" host.cpp -o $O/host_${d}_hid &
done
wait
for f in arduino due matrix esp32 esp32_core2 arduino_hid esp32_hid; do [[ -x $O/host_$f ]] || { echo "NOT BUILT: $f"; exit 1; }; done
echo "7 variants built"
