// A serial port: 8 data bits, no parity, one stop bit, with room for 4096 received bytes.
`default_nettype none

module uart #(parameter integer BIT = 100) (
    input  wire       clk,
    input  wire       resetn,
    input  wire       rxd,
    output wire       txd,
    input  wire       send,
    input  wire [7:0] send_data,
    output wire       busy,
    input  wire       take,
    output reg  [7:0] data,
    output wire       have,
    output reg        lost
);
    localparam integer W = $clog2(BIT + 1);

    reg [9:0]   out = 10'h3ff;
    reg [3:0]   left = 0;
    reg [W-1:0] tick = 0;
    assign txd = out[0];
    assign busy = left != 0;
    always @(posedge clk) begin
        if (!resetn) begin out <= 10'h3ff; left <= 0; tick <= 0; end
        else if (busy) begin
            if (tick == BIT - 1) begin tick <= 0; out <= {1'b1, out[9:1]}; left <= left - 1'b1; end
            else tick <= tick + 1'b1;
        end else if (send) begin out <= {1'b1, send_data, 1'b0}; left <= 10; tick <= 0; end
    end

    // The line is sampled in the middle of each bit. A start bit that is gone by then was noise,
    // and a byte without a stop bit is dropped.
    reg [2:0]   in = 3'b111;
    reg [3:0]   n = 0;
    reg [W-1:0] t = 0;
    reg [7:0]   s = 0;
    reg         got = 0;
    always @(posedge clk) begin
        in <= {in[1:0], rxd};
        got <= 0;
        if (!resetn) n <= 0;
        else if (n == 0) begin
            if (in[2:1] == 2'b10) begin n <= 1; t <= BIT / 2 - 1; end
        end else if (t != 0) t <= t - 1'b1;
        else begin
            t <= BIT - 1;
            if (n == 1) n <= in[1] ? 4'd0 : 4'd2;
            else if (n == 10) begin n <= 0; got <= in[1]; end
            else begin s <= {in[1], s[7:1]}; n <= n + 1'b1; end
        end
    end

    (* ram_style = "block" *) reg [7:0] fifo [0:4095];
    reg [11:0] head = 0, tail = 0;
    wire full = head + 1'b1 == tail;
    assign have = head != tail && !stale;
    reg stale = 1;   // the byte on data is still the one before
    wire step = take && have;
    wire [11:0] next = tail + step;
    always @(posedge clk) begin
        if (got && !full) fifo[head] <= s;
        data <= fifo[next];
        if (!resetn) begin head <= 0; tail <= 0; lost <= 0; stale <= 1; end
        else begin
            stale <= step || head == tail;
            tail <= next;
            if (got) begin if (full) lost <= 1; else head <= head + 1'b1; end
        end
    end
endmodule
`default_nettype wire
