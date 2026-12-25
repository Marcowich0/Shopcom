import { changeOffer } from '../api/actions.ts'
import type { Item, Offer } from '../api/types.ts'
import { formatDkk, keepUnits } from '../lib/format.ts'
import { ProductImage, ShopLink, Variant } from '../ui/bits.tsx'
import { Button } from '../ui/button.tsx'
import { Icon } from '../ui/icons.tsx'
import { toast, toastError } from '../ui/toast.ts'

/** Products that may or may not be the same. Marc decides, with both side by side. */
export function Matches({ item }: { item: Item }) {
  const suggested = item.offers.filter((offer) => offer.state === 'suggested')
  if (suggested.length === 0) return null

  const answer = (offer: Offer, state: 'accepted' | 'rejected') => {
    changeOffer(item.id, offer.id, { state }).then(
      () =>
        toast(state === 'accepted' ? `Added the price from ${offer.shopName}.` : `Won't suggest that one again.`, {
          action: {
            label: 'Undo',
            run: () => void changeOffer(item.id, offer.id, { state: 'suggested' }).catch(toastError),
          },
        }),
      toastError,
    )
  }

  return (
    <section id="matches" className="item-section">
      <h2>Is this the same product?</h2>
      <p className="section-text">Only the exact same one counts, with the same size, colour and version.</p>
      <ul className="matches">
        {suggested.map((offer) => (
          <li className="sheet match" key={offer.id}>
            <div className="match-table">
              <Side title="On your list" name={item.name} variant={item.variant} imageUrl={item.imageUrl} />
              <Side
                title={`At ${offer.shopName}`}
                name={offer.name}
                variant={offer.variant}
                imageUrl={offer.imageUrl}
                url={offer.url}
              />
            </div>
            <dl className="match-codes">
              <Code label="Barcode" mine={item.ean} theirs={offer.ean} />
              <Code label="Part number" mine={item.mpn} theirs={offer.mpn} />
              <div>
                <dt>Price</dt>
                <dd>{item.best ? formatDkk(item.best.priceDkk) : 'None yet'}</dd>
                <dd>{offer.priceDkk === null ? 'Not shown' : formatDkk(offer.priceDkk)}</dd>
              </div>
            </dl>
            {offer.matchReason && (
              <p className="match-reason">
                <Icon name="info" size={18} /> {offer.matchReason}
              </p>
            )}
            <div className="match-actions">
              <Button look="primary" icon="check" writes onClick={() => answer(offer, 'accepted')}>
                Same product
              </Button>
              <Button icon="close" writes onClick={() => answer(offer, 'rejected')}>
                Not the same
              </Button>
            </div>
          </li>
        ))}
      </ul>
    </section>
  )
}

function Side({
  title,
  name,
  variant,
  imageUrl,
  url,
}: {
  title: string
  name: string
  variant: string | null
  imageUrl: string | null
  url?: string
}) {
  return (
    <div className="match-side">
      <h3>{title}</h3>
      <ProductImage src={imageUrl} size="large" />
      <div>
        <p>{keepUnits(name)}</p>
        <Variant of={variant} />
      </div>
      {url && <ShopLink href={url}>See its page</ShopLink>}
    </div>
  )
}

/** One code of both products, and whether they agree. Unknown is not the same as different. */
function Code({ label, mine, theirs }: { label: string; mine: string | null; theirs: string | null }) {
  if (!mine && !theirs) return null
  const plain = (code: string) => code.replace(/^0+/, '').toUpperCase()
  const differs = mine !== null && theirs !== null && plain(mine) !== plain(theirs)
  return (
    <div data-differs={differs || undefined}>
      <dt>
        {label}
        {differs && <span className="match-differs">Different</span>}
      </dt>
      <dd>{mine ?? 'Unknown'}</dd>
      <dd>{theirs ?? 'Unknown'}</dd>
    </div>
  )
}
