/* The three functions mlkem-native needs, there is no C library on the board. */
#ifndef STRING_H
#define STRING_H
#include <stddef.h>
void *memcpy(void *restrict d, const void *restrict s, size_t n);
void *memset(void *d, int c, size_t n);
#endif
