import { type ReactNode, useState } from 'react'
import { isInstalled, useInstall } from '../lib/install.ts'
import { Button } from '../ui/button.tsx'
import { Segmented } from '../ui/field.tsx'
import { toast } from '../ui/toast.ts'

type Phone = 'android' | 'iphone'

export function PhoneHelp() {
  const [phone, setPhone] = useState<Phone>(/iPhone|iPad/.test(navigator.userAgent) ? 'iphone' : 'android')
  return (
    <>
      <Segmented<Phone>
        label="Your phone"
        value={phone}
        onChange={setPhone}
        options={[
          { value: 'android', label: 'Android' },
          { value: 'iphone', label: 'iPhone' },
        ]}
      />
      {phone === 'android' ? <Android /> : <IPhone />}
    </>
  )
}

function Android() {
  const install = useInstall()
  return (
    <>
      <h3 className="steps-title">Install</h3>
      {isInstalled() ? (
        <p className="steps-text">Shopcom is installed on this device.</p>
      ) : install ? (
        <Button icon="plus" onClick={install}>
          Install Shopcom
        </Button>
      ) : (
        <Steps>
          <li>Open this page in Chrome on the phone.</li>
          <li>
            Open the menu <b>⋮</b> and choose <b>Add to Home screen</b>, then <b>Install</b>.
          </li>
        </Steps>
      )}
      <h3 className="steps-title">Add a product from another app</h3>
      <Steps>
        <li>
          Find the product in the shop's app or website and press <b>Share</b>.
        </li>
        <li>
          Choose <b>Shopcom</b>. It may be under <b>More</b> the first time.
        </li>
        <li>
          Press <b>Add to list</b>.
        </li>
      </Steps>
    </>
  )
}

function IPhone() {
  const address = `${location.origin}/share?url=`
  const copy = async () => {
    try {
      await navigator.clipboard.writeText(address)
      toast('Copied.')
    } catch {
      toast("Couldn't copy. Press and hold the address instead.", { kind: 'error' })
    }
  }
  return (
    <>
      <h3 className="steps-title">Install</h3>
      <Steps>
        <li>Open this page in Safari on the iPhone.</li>
        <li>
          Press <b>Share</b>, then <b>Add to Home Screen</b>, then <b>Add</b>.
        </li>
      </Steps>
      <h3 className="steps-title">Put Shopcom in the share menu</h3>
      <p className="steps-text">
        An iPhone doesn't let web apps into its share menu, so a shortcut does it. You build it once, in about two
        minutes.
      </p>
      <Steps>
        <li>
          Open Apple's <b>Shortcuts</b> app and press <b>+</b>.
        </li>
        <li>
          Press the shortcut's name at the top, choose <b>Rename</b>, and call it <b>Add to Shopcom</b>.
        </li>
        <li>
          Press <b>ⓘ</b> at the bottom, turn on <b>Show in Share Sheet</b>, and press <b>Done</b>. A first block
          appears: "Receive … input from Share Sheet".
        </li>
        <li>
          In that block, press the list of types, choose <b>Clear</b>, then turn on only <b>URLs</b>,{' '}
          <b>Safari web pages</b> and <b>Text</b>.
        </li>
        <li>
          Search for the action <b>Get URLs from Input</b> and add it. It should say "Get URLs from Shortcut Input".
        </li>
        <li>
          Add the action <b>Get Item from List</b>. It should say "Get First Item from URLs".
        </li>
        <li>
          Add the action <b>URL Encode</b>. It should say "Encode Item from List".
        </li>
        <li>
          Add the action <b>Text</b>. Paste this address into it, then press <b>URL Encoded Text</b> above the keyboard
          to put it right after the <b>=</b>, without a space.
          <span className="copy">
            <code>{address}</code>
            <Button size="small" icon="copy" onClick={() => void copy()}>
              Copy
            </Button>
          </span>
        </li>
        <li>
          Add the action <b>Open URLs</b>. It should say "Open Text". Press <b>Done</b>.
        </li>
      </Steps>
      <p className="steps-text">
        Now press <b>Share</b> on a product page and choose <b>Add to Shopcom</b>. It opens in Safari, not in the
        installed app, so the first time you sign in there too.
      </p>
    </>
  )
}

function Steps({ children }: { children: ReactNode }) {
  return <ol className="steps">{children}</ol>
}
