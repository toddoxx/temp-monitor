// Stand-in for CoreFoundation + IOKit + libSystem, using the C signatures/layouts macmon and Stats use.
#include <stdint.h>
#include <stdlib.h>
#include <string.h>
#include <math.h>
uint32_t mach_task_self_ = 777;
char kCFTypeDictionaryKeyCallBacks[48], kCFTypeDictionaryValueCallBacks[48];
int live = 0;                                  // CF objects created minus released
typedef struct { int kind; char s[64]; double d; int n; } Obj;
static Obj *mk(int k, const char *s, double d){ Obj *o=calloc(1,sizeof *o); o->kind=k; if(s) strcpy(o->s,s); o->d=d; live++; return o; }
void CFRelease(void *o){ if(!o) abort(); live--; free(o); }
void *CFStringCreateWithCString(void *a, const char *s, uint32_t enc){ if(enc!=0x08000100) abort(); return mk(1,s,0); }
uint8_t CFStringGetCString(Obj *o, char *b, long n, uint32_t enc){ if(o->kind!=1||enc!=0x08000100) abort(); strncpy(b,o->s,n); return 1; }
void *CFNumberCreate(void *a, long type, int32_t *v){ if(type!=3) abort(); return mk(2,0,*v); }
void *CFDictionaryCreate(void *a, Obj **k, Obj **v, long n, void *kc, void *vc){
  if(n!=2||kc!=kCFTypeDictionaryKeyCallBacks||vc!=kCFTypeDictionaryValueCallBacks) abort();
  if(strcmp(k[0]->s,"PrimaryUsagePage")||v[0]->d!=0xff00||strcmp(k[1]->s,"PrimaryUsage")||v[1]->d!=5) abort();
  return mk(3,0,0); }
static const char *HN[]={"PMU tdie1","gas gauge battery","gas gauge battery","NAND CH0 temp","PMU tcal","broken"};
static double HV[]={55.5,31.2,30.9,38.4,51.8,-9200};
static Obj *svc[6];
void *IOHIDEventSystemClientCreate(void *a){ return mk(4,0,0); }
int32_t IOHIDEventSystemClientSetMatching(void *c, Obj *d){ if(d->kind!=3) abort(); return 1; }
void *IOHIDEventSystemClientCopyServices(void *c){ for(int i=0;i<6;i++) if(!svc[i]){svc[i]=calloc(1,sizeof(Obj)); svc[i]->n=i;} return mk(5,0,0); }
long CFArrayGetCount(Obj *a){ if(a->kind!=5) abort(); return 6; }
void *CFArrayGetValueAtIndex(Obj *a, long i){ return svc[i]; }
void *IOHIDServiceClientCopyProperty(Obj *s, Obj *k){ if(strcmp(k->s,"Product")) abort(); return mk(1,HN[s->n],0); }
void *IOHIDServiceClientCopyEvent(Obj *s, int64_t t, int32_t o, int64_t ts){ if(t!=15||o||ts) abort(); return mk(6,0,HV[s->n]); }
double IOHIDEventGetFloatValue(Obj *e, int32_t f){ if(e->kind!=6||f!=(15<<16)) abort(); return e->d; }
// --- SMC ---
typedef struct { uint8_t major,minor,build,reserved; uint16_t release; } Vers;
typedef struct { uint16_t version,length; uint32_t c,g,m; } PL;
typedef struct { uint32_t size,type; uint8_t attr; } Info;
typedef struct { uint32_t key; Vers v; PL p; Info i; uint8_t result,status,data8; uint32_t data32; uint8_t bytes[32]; } KD;
int intel = 0;
#define K(s) (((uint32_t)(s)[0]<<24)|((s)[1]<<16)|((s)[2]<<8)|(s)[3])
typedef struct { const char *k,*t; double v; } SK;
static SK ARM[]={{"#KEY","ui32",7},{"F0Ac","flt ",1200},{"Tp01","flt ",60},{"Te05","flt ",50},{"TsAP","flt ",99},{"Tg0f","flt ",45},{"Tp09","flt ",1.5}};
static SK X86[]={{"#KEY","ui32",7},{"TC0P","sp78",52.5},{"TC1C","sp78",61},{"TC2C","sp78",63},{"TG0D","sp78",58},{"TB1T","sp78",30.25},{"Tp0P","sp78",44}};
static int ndev; 
void *IOServiceMatching(const char *n){ if(strcmp(n,"AppleSMC")) abort(); return (void*)1; }
int IOServiceGetMatchingServices(uint32_t p, void *m, uint32_t *it){ if(p||m!=(void*)1) abort(); *it=9; ndev=0; return 0; }
uint32_t IOIteratorNext(uint32_t it){ if(it!=9) abort(); ndev++; if(intel) return ndev==1?100:0; return ndev==1?101:ndev==2?102:0; }
int IORegistryEntryGetName(uint32_t e, char *b){ strcpy(b, e==102?"AppleSMCKeysEndpoint":e==101?"SMCOther":"AppleSMC"); return 0; }
int IOObjectRelease(uint32_t o){ return 0; }
int IOServiceOpen(uint32_t d, uint32_t task, uint32_t type, uint32_t *c){ if(task!=777||type) abort(); if(!intel&&d!=102) abort(); *c=55; return 0; }
int IOServiceClose(uint32_t c){ return 0; }
int IOConnectCallStructMethod(uint32_t c, uint32_t sel, const KD *in, size_t isz, KD *out, size_t *osz){
  if(c!=55||sel!=2||isz!=80||*osz!=80||sizeof(KD)!=80) abort();
  SK *T = intel?X86:ARM; memset(out,0,sizeof *out);
  if(in->data8==8){ if(in->data32>=7) out->result=132; else out->key=K(T[in->data32].k); return 0; }
  for(int j=0;j<7;j++) if(K(T[j].k)==in->key){ SK s=T[j]; uint32_t sz=!strcmp(s.t,"sp78")?2:4;
    if(in->data8==9){ out->i.size=sz; out->i.type=K(s.t); return 0; }
    if(in->data8!=5||in->i.size!=sz) abort();
    if(!strcmp(s.t,"flt ")){ float f=s.v; memcpy(out->bytes,&f,4); }
    else if(!strcmp(s.t,"sp78")){ int16_t r=(int16_t)lrint(s.v*256); out->bytes[0]=(uint16_t)r>>8; out->bytes[1]=r&255; }
    else { out->bytes[3]=(uint8_t)s.v; } return 0; }
  out->result=132; return 0; }
