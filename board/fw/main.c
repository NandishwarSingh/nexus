/* What the board does: it makes its ML-KEM-768 key from the seed when it starts, says who it
 * is, gives its public key, and opens what was locked with that key. That is all of it.
 *
 * A message, both ways: 'N' 'X', kind, number, length (2 bytes), body, CRC-32 (4 bytes).
 * The CRC covers everything between the two letters and itself. Small end first.
 * An answer has the kind of its question with the top bit set and the same number, and its
 * body starts with one byte that says how it went. */
#include <stdint.h>
#include <stddef.h>
#include <string.h>
#include "mlkem_native.h"

#define PORT  (*(volatile uint32_t *)0x10000000)
#define STATE (*(volatile uint32_t *)0x10000004)
#define LEDS  (*(volatile uint32_t *)0x10000008)
#define ALIVE (*(volatile uint32_t *)0x1000000c)
#define SEED  ((const volatile uint32_t *)0x20000000)

enum { HELLO = 1, PUBLIC = 2, OPEN = 3, KEYS = 16, OPEN_WITH = 17 };
enum { FINE = 0, UNKNOWN = 1, BAD_LENGTH = 2, FAILED = 3 };
enum { PK = 1184, SK = 2400, CT = 1088, SS = 32, VERSION = 1 };
#ifdef VECTORS
enum { MOST = SK + CT };   /* the official test vectors bring their own keys */
#else
enum { MOST = CT };
#endif

static uint8_t pk[PK], sk[SK], name[32];
static uint8_t body[MOST] __attribute__((aligned(4)));
static uint8_t out[1 + PK + SK] __attribute__((aligned(4)));

static uint32_t now(void) { uint32_t c; __asm__ volatile("rdcycle %0" : "=r"(c)); return c; }

static const uint32_t crc_table[16] = {
    0x00000000, 0x1db71064, 0x3b6e20c8, 0x26d930ac, 0x76dc4190, 0x6b6b51f4, 0x4db26158, 0x5005713c,
    0xedb88320, 0xf00f9344, 0xd6d6a3e8, 0xcb61b38c, 0x9b64c2b0, 0x86d3d2d4, 0xa00ae278, 0xbdbdf21c};
static uint32_t crc(uint32_t c, uint8_t b) {
    c ^= b;
    c = (c >> 4) ^ crc_table[c & 15];
    return (c >> 4) ^ crc_table[c & 15];
}

static void put(uint8_t b) { while (STATE & 1) {} PORT = b; }

static void answer(uint8_t kind, uint8_t number, const uint8_t *b, uint32_t n) {
    uint8_t head[4] = {(uint8_t)(kind | 0x80), number, (uint8_t)n, (uint8_t)(n >> 8)};
    uint32_t c = ~0u;
    put('N'); put('X');
    for (uint32_t k = 0; k < 4; k++) { c = crc(c, head[k]); put(head[k]); }
    for (uint32_t k = 0; k < n; k++) { c = crc(c, b[k]); put(b[k]); }
    c = ~c;
    for (uint32_t k = 0; k < 4; k++) put((uint8_t)(c >> (8 * k)));
    ALIVE = 1;
}

/* One byte, or -1 when nothing came for 20 ms in the middle of a message. */
static int get(int wait_long) {
    uint32_t from = now();
    for (;;) {
        uint32_t v = PORT;
        if (!(v >> 31)) return (int)(v & 0xff);
        if (wait_long) ALIVE = 1;
        else if (now() - from > PATIENCE) return -1;
    }
}

static void wipe(volatile uint8_t *p, uint32_t n) { while (n--) *p++ = 0; }

static void work(uint8_t kind, uint8_t number, uint32_t n) {
    out[0] = FINE;
    LEDS = 3;
    switch (kind) {
    case HELLO:
        if (n != 0) goto length;
        out[1] = VERSION;
#ifdef VECTORS
        out[2] = 1;
#else
        out[2] = 0;
#endif
        for (uint32_t k = 0; k < 32; k++) out[3 + k] = name[k];
        answer(kind, number, out, 35);
        break;
    case PUBLIC:
        if (n != 0) goto length;
        for (uint32_t k = 0; k < PK; k++) out[1 + k] = pk[k];
        answer(kind, number, out, 1 + PK);
        break;
    case OPEN:
        if (n != CT) goto length;
        if (kem_dec(out + 1, body, sk)) goto failed;
        answer(kind, number, out, 1 + SS);
        break;
#ifdef VECTORS
    case KEYS:
        if (n != 64) goto length;
        if (kem_keypair_derand(out + 1, out + 1 + PK, body)) goto failed;
        answer(kind, number, out, 1 + PK + SK);
        break;
    case OPEN_WITH:
        if (n != SK + CT) goto length;
        if (kem_dec(out + 1, body + SK, body)) goto failed;
        answer(kind, number, out, 1 + SS);
        break;
#endif
    default:
        out[0] = UNKNOWN;
        answer(kind, number, out, 1);
        break;
    length:
        out[0] = BAD_LENGTH;
        answer(kind, number, out, 1);
        break;
    failed:
        out[0] = FAILED;
        answer(kind, number, out, 1);
    }
    wipe(out, sizeof out);
    wipe(body, sizeof body);
    LEDS = 1;
}

extern const uint8_t _start[], _check[];

/* The program and the seed must be exactly what was built, or nothing is answered at all. */
static int damaged(const uint8_t *b, const uint8_t *end, uint32_t want) {
    uint32_t c = ~0u;
    while (b < end) c = crc(c, *b++);
    return ~c != want;
}

int main(void) {
    uint32_t seed[16];
    for (int k = 0; k < 16; k++) seed[k] = SEED[k];
    int bad = damaged(_start, _check, *(const uint32_t *)_check) || damaged((const uint8_t *)seed, (const uint8_t *)(seed + 16), SEED[16]);
    if (bad) { LEDS = 0x81; for (;;) ALIVE = 1; }
    bad = kem_keypair_derand(pk, sk, (const uint8_t *)seed);
    wipe((volatile uint8_t *)seed, sizeof seed);
    if (bad) { LEDS = 0x82; for (;;) ALIVE = 1; }
    /* The key's name is the hash of its public half, which ML-KEM keeps inside the private one. */
    for (int k = 0; k < 32; k++) name[k] = sk[SK - 64 + k];
    LEDS = 1;
    for (;;) {
        int b = get(1);
        while (b == 'N') {
            b = get(0);
            if (b != 'X') continue;
            uint8_t head[4];
            uint32_t c = ~0u, n = 0, k;
            for (k = 0; k < 4 && (b = get(0)) >= 0; k++) { head[k] = (uint8_t)b; c = crc(c, head[k]); }
            if (k < 4) break;
            n = head[2] | (uint32_t)head[3] << 8;
            if (n > MOST) { b = -1; break; }
            for (k = 0; k < n && (b = get(0)) >= 0; k++) { body[k] = (uint8_t)b; c = crc(c, body[k]); }
            if (k < n) break;
            uint32_t want = 0;
            for (k = 0; k < 4 && (b = get(0)) >= 0; k++) want |= (uint32_t)b << (8 * k);
            if (k == 4 && want == ~c) work(head[0], head[1], n);
            b = -1;
        }
    }
}

/* The compiler asks for these by name. */
void *memcpy(void *restrict d, const void *restrict s, size_t n) {
    uint8_t *a = d; const uint8_t *b = s;
    if ((((uintptr_t)a | (uintptr_t)b) & 3) == 0) for (; n >= 4; n -= 4, a += 4, b += 4) *(uint32_t *)a = *(const uint32_t *)b;
    while (n--) *a++ = *b++;
    return d;
}
void *memset(void *d, int c, size_t n) {
    uint8_t *a = d;
    uint32_t w = (uint8_t)c * 0x01010101u;
    if (((uintptr_t)a & 3) == 0) for (; n >= 4; n -= 4, a += 4) *(uint32_t *)a = w;
    while (n--) *a++ = (uint8_t)c;
    return d;
}
