// A tiny stand-in for the parts of macOS that omlxtop calls, so that the calls
// can be tested on Linux. It checks its arguments and aborts on a wrong one.
// The numbers are made up. This is not Apple code.
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

enum { STR = 7, DICT, ARR, DATA, NUM, CHAN, SUB, SAMPLE, DELTA };
typedef struct obj { long type; int refs; char s[64]; const void *p; long n; int64_t v; int kind; struct obj **items; } obj;
#define CHECK(c) do { if (!(c)) { fprintf(stderr, "applestub: failed %s line %d\n", #c, __LINE__); abort(); } } while (0)
static int live = 0;
static obj *mk(long t) { obj *o = calloc(1, sizeof *o); o->type = t; o->refs = 1; live++; return o; }
static obj *is(const void *p, long t) { obj *o = (obj *)p; CHECK(o && o->type == t && o->refs > 0); return o; }
int applestub_live(void) { return live; }

void CFRelease(obj *o) { CHECK(o && o->refs > 0); if (--o->refs == 0) { live--; o->type = -1; } }
obj *CFStringCreateWithCString(void *a, const char *s, uint32_t enc) { CHECK(!a && enc == 0x08000100 && strlen(s) < 64); obj *o = mk(STR); strcpy(o->s, s); return o; }
unsigned char CFStringGetCString(obj *s, char *buf, long n, uint32_t enc) { is(s, STR); CHECK(enc == 0x08000100); if ((long)strlen(s->s) >= n) return 0; strcpy(buf, s->s); return 1; }
unsigned long CFGetTypeID(obj *o) { return o->type; }
unsigned long CFArrayGetTypeID(void) { return ARR; }
unsigned long CFDataGetTypeID(void) { return DATA; }
unsigned long CFNumberGetTypeID(void) { return NUM; }
long CFArrayGetCount(obj *a) { return is(a, ARR)->n; }
obj *CFArrayGetValueAtIndex(obj *a, long i) { is(a, ARR); CHECK(i >= 0 && i < a->n); return a->items[i]; }
long CFDataGetLength(obj *d) { return is(d, DATA)->n; }
const void *CFDataGetBytePtr(obj *d) { return is(d, DATA)->p; }
unsigned char CFNumberGetValue(obj *n, long kind, void *out) { is(n, NUM); CHECK(kind == 4); *(int64_t *)out = n->v; return 1; }
long CFDictionaryGetCount(obj *d) { return is(d, DICT)->n; }
obj *CFDictionaryCreateMutableCopy(void *a, long cap, obj *d) { CHECK(!a && cap == d->n); is(d, DICT); obj *o = mk(DICT); o->kind = d->kind; o->n = d->n; return o; }

static obj *str(const char *s) { static obj *pool[64]; static int n; for (int i = 0; i < n; i++) if (!strcmp(pool[i]->s, s)) return pool[i]; CHECK(n < 64); obj *o = calloc(1, sizeof *o); o->type = STR; o->refs = 1000000; strcpy(o->s, s); return pool[n++] = o; }
static obj *num(int64_t v) { obj *o = mk(NUM); o->v = v; return o; }

// The I/O registry. Entry 1 is the GPU, 2 the power manager, 3 the SMC.
static uint32_t pending; static int given;
obj *IOServiceMatching(const char *c) { obj *o = mk(DICT); strcpy(o->s, c); return o; }
int IOServiceGetMatchingServices(uint32_t port, obj *m, uint32_t *it) {
  CHECK(port == 0); is(m, DICT);
  pending = !strcmp(m->s, "AGXAccelerator") ? 1 : !strcmp(m->s, "AppleARMIODevice") ? 2 : !strcmp(m->s, "AppleSMC") ? 3 : 0;
  CHECK(pending); given = 0; *it = 100; CFRelease(m); return 0;
}
uint32_t IOIteratorNext(uint32_t it) { CHECK(it == 100); return given++ ? 0 : pending; }
int IOObjectRelease(uint32_t o) { CHECK(o >= 1 && o <= 100); return 0; }
int IORegistryEntryGetName(uint32_t e, char *b) { strcpy(b, e == 1 ? "AGXAcceleratorG15X" : e == 2 ? "pmgr" : "AppleSMCKeysEndpoint"); return 0; }
static uint32_t clocks[] = {0, 0, 338000000, 600, 618000000, 650, 1380000000, 900};
obj *IORegistryEntryCreateCFProperty(uint32_t e, obj *k, void *a, uint32_t opt) {
  CHECK(!a && opt == 0); is(k, STR);
  if (e == 1 && !strcmp(k->s, "gpu-core-count")) return num(40);
  if (e == 1 && !strcmp(k->s, "PerformanceStatistics")) { obj *o = mk(DICT); o->kind = 9; return o; }
  if (e == 2 && !strcmp(k->s, "voltage-states9")) { obj *o = mk(DATA); o->p = clocks; o->n = sizeof clocks; return o; }
  CHECK(!"unknown property"); return 0;
}

// The SMC, with four sensors.
uint32_t mach_task_self_ = 0x103;
int IOServiceOpen(uint32_t s, uint32_t task, uint32_t kind, uint32_t *conn) { CHECK(s == 3 && task == 0x103 && kind == 0); *conn = 55; return 0; }
typedef struct { uint32_t key; struct { uint8_t a, b, c, d; uint16_t e; } vers; struct { uint16_t a, b; uint32_t c, d, e; } lim; struct { uint32_t size, type; uint8_t attr; } info; uint8_t result, status, data8; uint32_t data32; uint8_t bytes[32]; } KeyData;
#define CC(s) ((uint32_t)(s)[0] << 24 | (uint32_t)(s)[1] << 16 | (uint32_t)(s)[2] << 8 | (uint32_t)(s)[3])
static struct { const char *k; float v; } smc[] = {{"Tg0a", 60}, {"Tg0b", 64}, {"Tg0c", 3}, {"Tp01", 51}, {"F0Ac", 2300}, {"PSTR", 41.5}, {"B0CT", 7}};
int IOConnectCallStructMethod(uint32_t conn, uint32_t sel, KeyData *in, size_t n, KeyData *out, size_t *m) {
  CHECK(conn == 55 && sel == 2 && n == 80 && sizeof(KeyData) == 80 && *m == 80);
  memset(out, 0, 80); int count = sizeof smc / sizeof *smc;
  if (in->data8 == 8) { CHECK((int)in->data32 < count); out->key = CC(smc[in->data32].k); return 0; }
  if (in->key == CC("#KEY")) { if (in->data8 == 9) { out->info.size = 4; out->info.type = CC("ui32"); } else { CHECK(in->data8 == 5 && in->info.size == 4); out->bytes[3] = count; } return 0; }
  for (int i = 0; i < count; i++) if (CC(smc[i].k) == in->key) {
    if (in->data8 == 9) { out->info.size = 4; out->info.type = CC("flt "); return 0; }
    CHECK(in->data8 == 5 && in->info.size == 4 && in->info.type == CC("flt ")); memcpy(out->bytes, &smc[i].v, 4); return 0;
  }
  out->result = 132; return 0;
}

// IOReport: GPU states, and energy that grows with real time.
#include <time.h>
static double now(void) { struct timespec t; clock_gettime(CLOCK_MONOTONIC, &t); return t.tv_sec + t.tv_nsec / 1e9; }
obj *IOReportCopyChannelsInGroup(obj *g, obj *sg, uint64_t a, uint64_t b, uint64_t c) {
  CHECK(!a && !b && !c); is(g, STR); obj *o = mk(DICT); o->n = 1;
  if (!strcmp(g->s, "Energy Model")) { CHECK(!sg); o->kind = 1; } else { CHECK(!strcmp(g->s, "GPU Stats") && !strcmp(is(sg, STR)->s, "GPU Performance States")); o->kind = 2; }
  return o;
}
void IOReportMergeChannels(obj *a, obj *b, void *z) { CHECK(!z); is(a, DICT); is(b, DICT); a->kind |= b->kind; a->n++; }
obj *IOReportCreateSubscription(void *a, obj *want, obj **out, uint64_t b, void *c) { CHECK(!a && !b && !c); is(want, DICT); CHECK(want->kind == 3); *out = mk(DICT); (*out)->kind = 3; return mk(SUB); }
typedef struct { double t; } sample;
static obj *chan(const char *g, const char *n, const char *u, int64_t v) { obj *o = calloc(1, sizeof *o); o->type = CHAN; o->refs = 1; snprintf(o->s, 64, "%s|%s|%s", g, n, u); o->v = v; return o; }
obj *IOReportCreateSamples(obj *s, obj *ch, void *z) { CHECK(!z); is(s, SUB); is(ch, DICT); obj *o = mk(SAMPLE); double t = now(); memcpy(&o->v, &t, 8); return o; }
obj *IOReportCreateSamplesDelta(obj *a, obj *b, void *z) {
  CHECK(!z); is(a, SAMPLE); is(b, SAMPLE); double t0, t1; memcpy(&t0, &a->v, 8); memcpy(&t1, &b->v, 8); double dt = t1 - t0; CHECK(dt > 0);
  obj *o = mk(DELTA), *l = calloc(1, sizeof *l); l->type = ARR; l->refs = 1; l->n = 5; l->items = calloc(5, sizeof(obj *));
  l->items[0] = chan("GPU Stats", "GPUPH", "", 0);
  l->items[1] = chan("Energy Model", "GPU Energy", "nJ", (int64_t)(28e9 * dt));
  l->items[2] = chan("Energy Model", "DIE_0_CPU Energy", "mJ", (int64_t)(3e3 * dt));
  l->items[3] = chan("Energy Model", "DIE_1_CPU Energy", "mJ", (int64_t)(1e3 * dt));
  l->items[4] = chan("Energy Model", "ANE", "mJ", 0);
  o->items = calloc(1, sizeof(obj *)); o->items[0] = l; return o;
}
obj *CFDictionaryGetValue(obj *d, obj *k) {
  is(k, STR);
  if (d->type == DELTA) { CHECK(!strcmp(k->s, "IOReportChannels")); return d->items[0]; }
  if (d->type == DICT && d->kind == 9 && !strcmp(k->s, "Device Utilization %")) { static obj n = {NUM, 1000000}; n.v = 88; return &n; }
  return 0;
}
static obj *part(obj *c, int i) { is(c, CHAN); char t[64]; strcpy(t, c->s); char *p = t; for (; i; i--) p = strchr(p, '|') + 1; char *e = strchr(p, '|'); if (e) *e = 0; return *p ? str(p) : 0; }
obj *IOReportChannelGetGroup(obj *c) { return part(c, 0); }
obj *IOReportChannelGetChannelName(obj *c) { return part(c, 1); }
obj *IOReportChannelGetUnitLabel(obj *c) { return part(c, 2); }
int64_t IOReportSimpleGetIntegerValue(obj *c, int32_t i) { CHECK(i == 0); return is(c, CHAN)->v; }
static struct { const char *n; int64_t t; } gpu[] = {{"OFF", 100}, {"P1", 100}, {"P2", 300}, {"P3", 500}, {"P4", 0}};
int32_t IOReportStateGetCount(obj *c) { is(c, CHAN); return 5; }
obj *IOReportStateGetNameForIndex(obj *c, int32_t i) { CHECK(i >= 0 && i < 5); return str(gpu[i].n); }
int64_t IOReportStateGetResidency(obj *c, int32_t i) { CHECK(i >= 0 && i < 5); return gpu[i].t; }

// Mach and sysctl.
static uint32_t calls;
uint32_t mach_host_self(void) { return 9; }
int host_statistics(uint32_t h, int32_t f, uint32_t *o, uint32_t *n) { CHECK(h == 9 && f == 3 && *n == 4); calls++; o[0] = 4294967290u + 20 * calls; o[1] = 5 * calls; o[2] = 75 * calls; o[3] = 0; return 0; }
typedef struct { uint32_t free, active, inactive, wire; uint64_t a[9]; uint32_t purgeable, speculative; uint64_t dec, comp, swapins, swapouts; uint32_t compressor, throttled, external, internal; uint64_t total; } vmstat;
int host_statistics64(uint32_t h, int32_t f, vmstat *o, uint32_t *n) {
  CHECK(h == 9 && f == 4 && *n == 38 && sizeof *o == 152); memset(o, 0, sizeof *o);
  o->active = 1000000; o->inactive = 900000; o->wire = 500000; o->speculative = 10000; o->compressor = 200000; o->purgeable = 10000; o->external = 600000; o->swapins = 1000 * calls; return 0;
}
int sysctlbyname(const char *k, void *o, size_t *n, void *nw, size_t nn) {
  CHECK(!nw && !nn); char buf[64]; size_t len; int32_t i; int64_t l; 
  if (!strcmp(k, "hw.pagesize")) { l = 16384; memcpy(buf, &l, len = 8); }
  else if (!strcmp(k, "hw.memsize")) { l = 48LL << 30; memcpy(buf, &l, len = 8); }
  else if (!strcmp(k, "machdep.cpu.brand_string")) { strcpy(buf, "Apple M3 Max"); len = 13; }
  else if (!strcmp(k, "kern.osproductversion")) { strcpy(buf, "26.2"); len = 5; }
  else if (!strcmp(k, "kern.memorystatus_vm_pressure_level")) { i = 2; memcpy(buf, &i, len = 4); }
  else if (!strcmp(k, "vm.swapusage")) { int64_t s[4] = {4LL << 30, 3LL << 30, 1LL << 30, 1}; memcpy(buf, s, len = 32); }
  else return -1;
  if (!o) { *n = len; return 0; } CHECK(*n >= len); memcpy(o, buf, len); *n = len; return 0;
}
uint32_t notify_register_check(const char *k, int *t) { CHECK(!strcmp(k, "com.apple.system.thermalpressurelevel")); *t = 77; return 0; }
uint32_t notify_get_state(int t, uint64_t *s) { CHECK(t == 77); *s = 1; return 0; }
