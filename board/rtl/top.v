// The board's half of the lock: a PicoRV32, 96 KB of memory, a serial port and the key.
// The processor derives the ML-KEM-768 key from a 64-byte seed when it starts, and from
// then on only answers questions. Nothing it understands gives the seed or the key back.
`default_nettype none

module top #(
    parameter integer BIT = 100,          // clock cycles in one serial bit: 1 Mbaud at 100 MHz
    parameter integer WORDS = 24576,      // 96 KB
    parameter integer PATIENCE = 28       // the watchdog waits 2^27 cycles, 1.3 seconds
) (
    input  wire       clk100,
    input  wire       uart_rxd,
    output wire       uart_txd,
    output reg  [7:0] led
);
    wire clk = clk100;

    // Starts by itself after configuration, and again when the program stops answering.
    reg  [PATIENCE-1:0] idle = 0;
    reg  [5:0] boot = 0;
    wire resetn = &boot;
    wire hung = idle[PATIENCE-1];
    reg  restarted = 0;
    always @(posedge clk) begin
        if (hung) begin boot <= 0; restarted <= 1; end
        else if (!resetn) boot <= boot + 1'b1;
        if (hung || !resetn || kick) idle <= 0;
        else idle <= idle + 1'b1;
    end

    wire        valid, instr, trap;
    reg         ready;
    wire [31:0] addr, wdata;
    wire [3:0]  wstrb;
    wire [31:0] rdata;

    picorv32 #(
        .ENABLE_COUNTERS(1), .ENABLE_COUNTERS64(0), .BARREL_SHIFTER(1), .COMPRESSED_ISA(0),
        .ENABLE_MUL(0), .ENABLE_FAST_MUL(1), .ENABLE_DIV(0), .ENABLE_IRQ(0),
        .TWO_CYCLE_COMPARE(1), .TWO_CYCLE_ALU(1), .CATCH_MISALIGN(1), .CATCH_ILLINSN(1),
        .PROGADDR_RESET(32'h0), .STACKADDR(WORDS * 4)
    ) cpu (
        .clk(clk), .resetn(resetn), .trap(trap),
        .mem_valid(valid), .mem_instr(instr), .mem_ready(ready), .mem_addr(addr),
        .mem_wdata(wdata), .mem_wstrb(wstrb), .mem_rdata(rdata),
        .irq(32'b0), .pcpi_wr(1'b0), .pcpi_rd(32'b0), .pcpi_wait(1'b0), .pcpi_ready(1'b0)
    );

    // 0x0000_0000 memory, 0x1000_0000 devices, 0x2000_0000 the seed.
    wire go = valid && !ready;
    wire in_mem = addr[31:28] == 4'h0, in_dev = addr[31:28] == 4'h1, in_seed = addr[31:28] == 4'h2;

    wire [31:0] mem_q, seed_q;
    memory #(.WORDS(WORDS)) ram (.clk(clk), .addr(addr[2 +: $clog2(WORDS)]), .we(go && in_mem ? wstrb : 4'b0), .d(wdata), .q(mem_q));
    seed key (.clk(clk), .addr(addr[6:2]), .q(seed_q));

    wire [7:0] rx_data;
    wire rx_have, rx_lost, tx_busy;
    wire dev = go && in_dev;
    wire kick = dev && addr[3:2] == 2'd3 && |wstrb;
    uart #(.BIT(BIT)) serial (
        .clk(clk), .resetn(resetn), .rxd(uart_rxd), .txd(uart_txd),
        .send(dev && addr[3:2] == 2'd0 && wstrb[0]), .send_data(wdata[7:0]), .busy(tx_busy),
        .take(dev && addr[3:2] == 2'd0 && wstrb == 0), .data(rx_data), .have(rx_have), .lost(rx_lost)
    );

    // Everything answers one cycle after it was asked.
    reg [31:0] dev_q;
    assign rdata = in_mem ? mem_q : in_seed ? seed_q : dev_q;
    always @(posedge clk) begin
        ready <= go && resetn;
        if (!resetn) led <= 0;
        else begin
            if (dev) case (addr[3:2])
                2'd0: dev_q <= {!rx_have, 23'b0, rx_data};
                2'd1: dev_q <= {29'b0, restarted, rx_lost, tx_busy};
                default: dev_q <= 0;
            endcase
            if (dev && addr[3:2] == 2'd2 && wstrb[0]) led <= wdata[7:0];
        end
    end
endmodule

module memory #(parameter integer WORDS = 1024) (
    input  wire                     clk,
    input  wire [$clog2(WORDS)-1:0] addr,
    input  wire [3:0]               we,
    input  wire [31:0]              d,
    output reg  [31:0]              q
);
    (* ram_style = "block" *) reg [31:0] m [0:WORDS-1];
    initial $readmemh("firmware.mem", m);
    integer k;
    always @(posedge clk) begin
        for (k = 0; k < 4; k = k + 1) if (we[k]) m[addr][8*k +: 8] <= d[8*k +: 8];
        q <= m[addr];
    end
endmodule

// Sixteen words of read-only memory that hold the seed, and one with its CRC-32. A finished design gets its own seed
// by changing this one block, see scripts/seal.tcl. Until then it holds the test seed, which
// is public and which the hub refuses.
module seed (input wire clk, input wire [4:0] addr, output wire [31:0] q);
`ifdef SIM
    reg [31:0] m [0:31], r;
    initial $readmemh("seed.mem", m);
    always @(posedge clk) r <= m[addr];
    assign q = r;
`else
    (* DONT_TOUCH = "yes" *) RAMB18E1 #(
        .RAM_MODE("SDP"), .READ_WIDTH_A(36), .WRITE_WIDTH_B(36), .DOA_REG(0), .DOB_REG(0),
        .INIT_00(256'h1f1e1d1c1b1a191817161514131211100f0e0d0c0b0a09080706050403020100),
        .INIT_01(256'h3f3e3d3c3b3a393837363534333231302f2e2d2c2b2a29282726252423222120),
        .INIT_02(256'h100ece8c)
    ) rom (
        .CLKARDCLK(clk), .ENARDEN(1'b1), .ADDRARDADDR({4'b0, addr, 5'b0}), .REGCEAREGCE(1'b0), .RSTRAMARSTRAM(1'b0), .RSTREGARSTREG(1'b0), .WEA(2'b0),
        .CLKBWRCLK(clk), .ENBWREN(1'b0), .ADDRBWRADDR(14'b0), .REGCEB(1'b0), .RSTRAMB(1'b0), .RSTREGB(1'b0), .WEBWE(4'b0),
        .DIADI(16'b0), .DIBDI(16'b0), .DIPADIP(2'b0), .DIPBDIP(2'b0), .DOADO(q[15:0]), .DOBDO(q[31:16]), .DOPADOP(), .DOPBDOP()
    );
`endif
endmodule
`default_nettype wire
