/* How mlkem-native is built for the board: ML-KEM-768, plain C, no source of random numbers. */
#ifndef NEXUS_MLKEM_CONFIG_H
#define NEXUS_MLKEM_CONFIG_H
#define MLK_CONFIG_PARAMETER_SET 768
#define MLK_CONFIG_NAMESPACE_PREFIX kem
#define MLK_CONFIG_NO_RANDOMIZED_API
#define MLK_CONFIG_NO_ENCAPS_API
#define MLK_CONFIG_SERIAL_FIPS202_ONLY
#define MLK_CONFIG_INTERNAL_API_QUALIFIER static
#endif
