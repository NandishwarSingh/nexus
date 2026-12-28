# Puts a seed into the finished design and writes the file for the board. Used by seal.sh.
# vivado -mode batch -source seal.tcl -tclargs top.dcp SEED OUT.bit     SEED holds three lines of 64 hex digits
lassign $argv dcp seed out
open_checkpoint $dcp
set f [open $seed r]
gets $f low
gets $f high
gets $f check
close $f
set rom [get_cells key/rom]
set_property INIT_00 256'h$low $rom
set_property INIT_01 256'h$high $rom
set_property INIT_02 256'h$check $rom
write_bitstream -force $out
puts "RESULT sealed"
