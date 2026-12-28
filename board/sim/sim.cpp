// Runs the board's design in Verilator behind a pseudo terminal, so the hub's own code can talk
// to it as if it were plugged in: sim LINK, then open LINK as a serial port.
#include <cstdio>
#include <cstdlib>
#include <deque>
#include <fcntl.h>
#include <termios.h>
#include <unistd.h>
#include "Vtop.h"
#include "verilated.h"

int main(int argc, char **argv) {
    if (argc < 2) { fprintf(stderr, "usage: sim LINK\n"); return 2; }
    int pty = posix_openpt(O_RDWR | O_NOCTTY | O_NONBLOCK);
    if (pty < 0 || grantpt(pty) || unlockpt(pty)) { perror("pty"); return 1; }
    int hold = open(ptsname(pty), O_RDWR | O_NOCTTY);   // keeps it alive between two openings
    termios t; tcgetattr(hold, &t); cfmakeraw(&t); tcsetattr(hold, TCSANOW, &t);
    unlink(argv[1]);
    if (symlink(ptsname(pty), argv[1])) { perror(argv[1]); return 1; }

    VerilatedContext ctx;
    Vtop top(&ctx);
    std::deque<unsigned char> in;
    int in_bits = 0, in_t = 0, out_n = 0, out_t = 0;
    unsigned in_word = 0, out_byte = 0;
    unsigned long long cycles = 0;
    int led = -1;
    top.uart_rxd = 1;
    for (;; cycles++) {
        top.clk100 = 1; top.eval();
        top.clk100 = 0; top.eval();
        if (in_bits == 0 && !in.empty()) { in_word = 0x200u | in.front() << 1; in.pop_front(); in_bits = 10; in_t = 0; }
        if (in_bits) {
            top.uart_rxd = in_word & 1;
            if (++in_t == SERIAL_BIT) { in_t = 0; in_word >>= 1; if (--in_bits == 0) top.uart_rxd = 1; }
        }
        if (out_n == 0) { if (!top.uart_txd) { out_n = 1; out_t = SERIAL_BIT / 2; out_byte = 0; } }
        else if (--out_t == 0) {
            out_t = SERIAL_BIT;
            if (out_n >= 2 && out_n <= 9) out_byte |= (unsigned)top.uart_txd << (out_n - 2);
            if (out_n++ == 10) { unsigned char b = out_byte; while (write(pty, &b, 1) != 1) usleep(50); out_n = 0; }
        }
        if (top.led != led) { led = top.led; fprintf(stderr, "%llu cycles, lights %02x\n", cycles, led); }
        if ((cycles & 1023) == 0 && in.size() < 4096) {
            unsigned char b[512];
            ssize_t n = read(pty, b, sizeof b);
            for (ssize_t k = 0; k < n; k++) in.push_back(b[k]);
        }
    }
}
