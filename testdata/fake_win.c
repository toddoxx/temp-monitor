// Stand-in for gdi32, kernel32 and pdh, laid out as in d3dkmthk.h, winioctl.h and pdh.h.
#include <stdint.h>
#include <stdlib.h>
#include <string.h>
#include <uchar.h>
typedef char16_t W;
static int wcmp(const W*a,const W*b){ while(*a&&*a==*b){a++;b++;} return *a-*b; }
static void wcpy(W*d,const W*s){ while((*d++=*s++)); }
int open_adapters=0, open_handles=0; uint32_t dummy;
typedef struct { uint32_t h; struct{uint32_t lo; int32_t hi;} luid; uint32_t src; int32_t b; } AI;
typedef struct { uint32_t n; AI *p; } EA;
typedef struct { uint32_t h; int32_t type; void *data; uint32_t size; } QA;
typedef struct { W a[260],b[260],c[260],d[260]; } REG;
typedef struct { uint32_t idx; uint64_t m1,m2,m3,bw,pcie; uint32_t fan,power,temp; uint8_t ov; } PERF;
int32_t D3DKMTEnumAdapters2(EA *e){ if(!e->p){ e->n=2; return 0; } if(e->n<2) abort(); e->n=2; e->p[0].h=11; e->p[1].h=12; open_adapters+=2; return 0; }
int32_t D3DKMTQueryAdapterInfo(QA *q){
  if(q->type==8){ if(q->size!=sizeof(REG)) abort(); wcpy(((REG*)q->data)->a, q->h==11?u"NVIDIA GeForce RTX 4070":u"Microsoft Basic Render Driver"); return 0; }
  if(q->type==62){ if(q->size!=sizeof(PERF)||sizeof(PERF)!=64) abort(); ((PERF*)q->data)->temp = q->h==11?487:0; return 0; }
  abort(); }
int32_t D3DKMTCloseAdapter(uint32_t *h){ if(*h!=11&&*h!=12) abort(); open_adapters--; return 0; }
void *CreateFileW(const W *p, uint32_t acc, uint32_t share, void *s, uint32_t disp, uint32_t fl, void *t){
  if(acc||share!=3||disp!=3) abort(); if(!wcmp(p,u"\\\\.\\PhysicalDrive0")){ open_handles++; return (void*)0x40; }
  if(!wcmp(p,u"\\\\.\\PhysicalDrive2")){ open_handles++; return (void*)0x42; } return (void*)-1; }
int CloseHandle(void *h){ open_handles--; return 1; }
typedef struct { uint32_t ver,size; int16_t crit,warn; uint16_t cnt; uint8_t r0[2]; uint32_t r1[2]; struct { uint16_t idx; int16_t t,o,u; uint8_t a,b,c,r; uint32_t r1; } i[2]; } TD;
int DeviceIoControl(void *h, uint32_t code, uint32_t *in, uint32_t insz, uint8_t *out, uint32_t outsz, uint32_t *ret, void *ov){
  if(code!=0x2D1400||insz<12||in[1]) abort(); memset(out,0,outsz);
  if(in[0]==0){ uint32_t *d=(uint32_t*)out; d[3]=0; d[4]=40; strcpy((char*)out+40,"Samsung SSD 990 PRO  "); *ret=64; return 1; }
  if(h==(void*)0x42) return 0;                         // a drive with no temperature support
  if(in[0]==52){ TD t={0}; t.size=sizeof t; t.cnt=2; t.i[0].t=41; t.i[1].idx=1; t.i[1].t=(int16_t)0x8000; memcpy(out,&t,sizeof t); *ret=sizeof t; return 1; }
  return 0; }
typedef struct { uint32_t st; union { int32_t l; double d; int64_t ll; }; } FV;
typedef struct { W *name; FV v; } IT;
int32_t PdhOpenQueryW(void *s, uintptr_t u, void **q){ *q=(void*)0x99; return 0; }
int32_t PdhAddEnglishCounterW(void *q, const W *p, uintptr_t u, void **c){ if(wcmp(p,u"\\Thermal Zone Information(*)\\High Precision Temperature")) return 0xC0000BB9; *c=(void*)0x98; return 0; }
int32_t PdhCollectQueryData(void *q){ if(q!=(void*)0x99) abort(); return 0; }
int32_t PdhGetFormattedCounterArrayW(void *c, uint32_t fmt, uint32_t *sz, uint32_t *n, IT *it){
  if(c!=(void*)0x98||fmt!=0x200) abort(); uint32_t need=2*sizeof(IT)+64; if(!it||*sz<need){ *sz=need; *n=2; return 0x800007D2; }
  it[0].name=u"\\_TZ.TZ00"; it[0].v.st=0; it[0].v.d=3231.5; it[1].name=u"\\_TZ.BAD"; it[1].v.st=0; it[1].v.d=0; *n=2; return 0; }
