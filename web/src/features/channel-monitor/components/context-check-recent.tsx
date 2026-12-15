import { ChevronRight } from 'lucide-react'

import { EmptyState } from '@/components/empty-state'
import { Button } from '@/components/ui/button'
import {
  Collapsible,
  CollapsibleContent,
  CollapsibleTrigger,
} from '@/components/ui/collapsible'
import { formatNumber } from '@/lib/format'

import type { ContextCheckSample } from '../lib/context-check'
import {
  contextCheckChannelName,
  contextCheckModelName,
} from '../lib/context-check-groups'
import { ContextCheckSampleList } from './context-check-samples'

export function ContextCheckRecent(props: {
  samples: readonly ContextCheckSample[]
  channelNames: ReadonlyMap<number, string>
}) {
  if (!props.samples.length) {
    return (
      <EmptyState bordered title='保留期内暂无问题样本' className='min-h-40' />
    )
  }

  const channels = new Map<number, Map<string, ContextCheckSample[]>>()
  for (const sample of props.samples) {
    let models = channels.get(sample.channel_id)
    if (!models) {
      models = new Map()
      channels.set(sample.channel_id, models)
    }
    const samples = models.get(sample.model)
    if (samples) samples.push(sample)
    else models.set(sample.model, [sample])
  }

  return (
    <section aria-label='保留期问题样本' className='space-y-2'>
      <p className='text-muted-foreground text-xs'>
        保留期内最新的输入归因异常、输入或输出疑似偏高样本，最多 100 条。
      </p>
      <ul className='divide-y rounded-lg border'>
        {Array.from(channels, ([id, models]) => (
          <li key={id}>
            <Collapsible>
              <CollapsibleTrigger
                render={<Button variant='ghost' />}
                className='group h-auto w-full justify-start py-2 text-left whitespace-normal'
              >
                <ChevronRight
                  className='text-muted-foreground group-aria-expanded:rotate-90'
                  aria-hidden='true'
                />
                <span className='[overflow-wrap:anywhere]'>
                  {contextCheckChannelName(props.channelNames, id)}
                </span>
                <span className='text-muted-foreground font-mono text-xs'>
                  #{id}
                </span>
              </CollapsibleTrigger>
              <CollapsibleContent className='space-y-1 px-3 pb-2'>
                {Array.from(models, ([model, samples]) => (
                  <Collapsible key={model} className='border-l pl-2'>
                    <CollapsibleTrigger
                      render={<Button size='sm' variant='ghost' />}
                      className='group h-auto w-full justify-start py-1.5 text-left whitespace-normal'
                    >
                      <ChevronRight
                        className='text-muted-foreground group-aria-expanded:rotate-90'
                        aria-hidden='true'
                      />
                      <span className='font-mono [overflow-wrap:anywhere]'>
                        {contextCheckModelName(model)}
                      </span>
                      <span className='text-muted-foreground shrink-0 text-xs'>
                        {formatNumber(samples.length)} 条
                      </span>
                    </CollapsibleTrigger>
                    <CollapsibleContent className='space-y-2 pb-2'>
                      <ContextCheckSampleList samples={samples} showProtocol />
                    </CollapsibleContent>
                  </Collapsible>
                ))}
              </CollapsibleContent>
            </Collapsible>
          </li>
        ))}
      </ul>
    </section>
  )
}
