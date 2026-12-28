# vivado -mode batch -source scripts/build.tcl -tclargs FIRMWARE.mem OUT
# Run from board/. Writes OUT/top.dcp, OUT/top.bit (with the public test seed) and the reports.
lassign $argv firmware out
file mkdir $out
file copy -force $firmware firmware.mem
read_verilog [list rtl/top.v rtl/uart.v vendor/picorv32.v]
read_mem firmware.mem
read_xdc constraints/mimas_a7_mini.xdc
synth_design -top top -part xc7a35tftg256-1
opt_design
place_design
phys_opt_design
route_design
report_timing_summary -max_paths 5 -file $out/timing.rpt
report_utilization -file $out/utilization.rpt
report_drc -file $out/drc.rpt
set wns [get_property SLACK [get_timing_paths -max_paths 1 -nworst 1 -setup]]
set whs [get_property SLACK [get_timing_paths -max_paths 1 -nworst 1 -hold]]
puts "RESULT setup $wns ns, hold $whs ns"
write_checkpoint -force $out/top.dcp
if {$wns < 0 || $whs < 0} { puts "RESULT timing not met"; exit 1 }
write_bitstream -force $out/top.bit
puts "RESULT done"
