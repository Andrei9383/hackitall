import type { ReactNode } from 'react'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { Select, SelectContent, SelectGroup, SelectItem, SelectLabel, SelectTrigger, SelectValue } from '@/components/ui/select'
import { LEGEND } from '@/lib/colors'
import type { Context } from '@/lib/contexts'
import { cn } from '@/lib/utils'

export function Panel({ title, description, children, className, actions }: { title: ReactNode; description?: ReactNode; children: ReactNode; className?: string; actions?: ReactNode }) {
  return (
    <Card className={cn('gap-3', className)}>
      <CardHeader className="flex flex-row items-start justify-between gap-4">
        <div className="space-y-1">
          <CardTitle className="text-base">{title}</CardTitle>
          {description && <CardDescription>{description}</CardDescription>}
        </div>
        {actions}
      </CardHeader>
      <CardContent>{children}</CardContent>
    </Card>
  )
}

export function Stat({ label, value, sub, tone }: { label: string; value: ReactNode; sub?: ReactNode; tone?: 'bad' | 'good' }) {
  return (
    <div className="rounded-lg border bg-card px-4 py-3">
      <div className="text-xs text-muted-foreground">{label}</div>
      <div className={cn('mt-1 text-2xl font-semibold tabular-nums', tone === 'bad' && 'text-[#eb6263]', tone === 'good' && 'text-[#0aac23]')}>{value}</div>
      {sub && <div className="mt-0.5 text-xs text-muted-foreground">{sub}</div>}
    </div>
  )
}

export function StrategyLegend({ className }: { className?: string }) {
  return (
    <div className={cn('flex flex-wrap gap-x-4 gap-y-1 text-xs text-muted-foreground', className)}>
      {LEGEND.map(l => (
        <span key={l.label} className="inline-flex items-center gap-1.5">
          <span className="inline-block size-2.5 rounded-sm" style={{ background: l.color }} />
          {l.label}
        </span>
      ))}
    </div>
  )
}

export function Swatch({ color }: { color: string }) {
  return <span className="inline-block size-2.5 shrink-0 rounded-sm" style={{ background: color }} />
}

/** Picks one context (strategy table), grouped by card, newest first. */
export function ContextPicker({ contexts, value, onChange, className }: { contexts: Context[]; value: string | null; onChange: (k: string) => void; className?: string }) {
  const groups = new Map<string, Context[]>()
  for (const c of contexts) {
    const g = c.run ? c.title : 'This app'
    if (!groups.has(g)) groups.set(g, [])
    groups.get(g)!.push(c)
  }
  return (
    <Select value={value ?? undefined} onValueChange={onChange}>
      <SelectTrigger className={cn('w-full max-w-xl', className)}>
        <SelectValue placeholder="Pick a result" />
      </SelectTrigger>
      <SelectContent className="max-h-[60vh]">
        {[...groups.entries()].map(([g, cs]) => (
          <SelectGroup key={g}>
            <SelectLabel className="max-w-xl truncate">{g}</SelectLabel>
            {cs.map(c => (
              <SelectItem key={c.key} value={c.key}>
                <span className="truncate">{c.label}</span>
                <span className="ml-2 text-xs text-muted-foreground">{c.run ? `run ${c.run.id}` : ''}{c.games ? ` · ${c.games} games` : ''}</span>
              </SelectItem>
            ))}
          </SelectGroup>
        ))}
      </SelectContent>
    </Select>
  )
}

export function Empty({ children }: { children: ReactNode }) {
  return <div className="rounded-lg border border-dashed p-8 text-center text-sm text-muted-foreground">{children}</div>
}
