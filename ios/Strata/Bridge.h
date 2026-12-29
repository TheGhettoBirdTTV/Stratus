// The core's three functions (native/net/ios).
typedef void (*strata_emit)(const char *json, int length);
extern char *StrataStart(char *dir, char *master, char *version, strata_emit emit);
extern void StrataSend(char *json, int length);
