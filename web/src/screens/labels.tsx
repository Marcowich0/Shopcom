import { type FormEvent, useId, useState } from 'react'
import { addProject, labelItem } from '../api/actions.ts'
import { useData } from '../api/cache.ts'
import type { Buyer, ItemsResponse, ProjectRef } from '../api/types.ts'
import { chooseLabels, useLabelling } from '../lib/labelling.ts'
import { buyerNames, type LabelFilter, type Labels } from '../lib/labels.ts'
import { keepFocus } from '../lib/focus.ts'
import { useProjects } from '../lib/projects.ts'
import { itemTitle } from '../lib/format.ts'
import { Note } from '../ui/bits.tsx'
import { Button } from '../ui/button.tsx'
import { Dialog } from '../ui/dialog.tsx'
import { Field, Segmented, TextInput } from '../ui/field.tsx'
import { Icon } from '../ui/icons.tsx'

/** Marks what the company buys. Personal is the usual, so it has no mark. */
export function CompanyMark({ buyer }: { buyer: Buyer | undefined }) {
  return buyer === 'company' ? <span className="company-mark">Company</span> : null
}

/** The labels of an item, to read. */
export function LabelsText({ of }: { of: Labels | undefined }) {
  if (!of || (!of.project && of.buyer !== 'company')) return null
  return (
    <p className="labels">
      {of.project && (
        <span className="label-project">
          <span className="hidden">Project: </span>
          {of.project.name}
        </span>
      )}
      <CompanyMark buyer={of.buyer} />
    </p>
  )
}

/** The labels of an item, and the way to change them. */
export function LabelsButton({
  project,
  buyer,
  name,
  onClick,
}: {
  project: ProjectRef | null
  /** Left out where only the project can be changed. */
  buyer?: Buyer
  name: string
  onClick: () => void
}) {
  return (
    <button type="button" className="labels labels-button" onClick={onClick}>
      <Icon name={project ? 'project' : 'plus'} size={16} />
      <span className="label-project">{project ? project.name : 'Add project'}</span>
      <CompanyMark buyer={buyer} />
      <span className="hidden">
        : change the project{buyer && ' or buyer'} of {name}
      </span>
    </button>
  )
}

/** Asks for the project, the buyer, or both. What is left out of `labels` is not asked. */
export function LabelsDialog({
  title,
  name,
  labels,
  onSave,
  onClose,
}: {
  title: string
  name?: string
  labels: Partial<Labels>
  onSave: (labels: Partial<Labels>) => Promise<unknown>
  onClose: () => void
}) {
  const projects = useProjects()
  const [buyer, setBuyer] = useState(labels.buyer)
  const [project, setProject] = useState(labels.project)
  const [newName, setNewName] = useState('')
  const [failure, setFailure] = useState<string | null>(null)
  const [busy, setBusy] = useState(false)
  const group = useId()
  const typed = newName.trim()

  const submit = async (event: FormEvent) => {
    event.preventDefault()
    setBusy(true)
    setFailure(null)
    try {
      const chosen: Partial<Labels> = {}
      if (buyer) chosen.buyer = buyer
      if (project !== undefined) chosen.project = typed ? await addProject(typed) : project
      await onSave(chosen)
      onClose()
    } catch (error) {
      setBusy(false)
      setFailure((error as Error).message)
    }
  }

  return (
    <Dialog title={title} onClose={onClose}>
      <form className="form" onSubmit={(event) => void submit(event)} noValidate>
        {name && <p className="labels-of">{name}</p>}
        {buyer && (
          <div className="labels-part">
            <h3 aria-hidden="true">Who buys it?</h3>
            <Segmented<Buyer>
              label="Who buys it?"
              value={buyer}
              onChange={setBuyer}
              options={[
                { value: 'personal', label: buyerNames.personal },
                { value: 'company', label: buyerNames.company },
              ]}
            />
            <p className="field-hint">Personal and company items are never in the same order.</p>
          </div>
        )}
        {project !== undefined && (
          <>
            <fieldset className="labels-part">
              <legend>Project</legend>
              <div className="project-choices">
                {[null, ...(projects ?? [])].map((one) => (
                  <label key={one?.id ?? 'none'}>
                    <input
                      type="radio"
                      name={group}
                      checked={!typed && (project?.id ?? null) === (one?.id ?? null)}
                      onChange={() => {
                        setProject(one && { id: one.id, name: one.name })
                        setNewName('')
                      }}
                    />
                    <span>{one ? one.name : 'No project'}</span>
                  </label>
                ))}
              </div>
            </fieldset>
            <Field label="New project" optional hint="Type a name to make a new project and use it here.">
              <TextInput value={newName} onChange={setNewName} autoComplete="off" maxLength={60} />
            </Field>
          </>
        )}
        {failure && (
          <div role="alert">
            <Note kind="bad">
              <p>{failure}</p>
            </Note>
          </div>
        )}
        <div className="form-actions">
          <Button type="submit" look="primary" busy={busy} writes>
            Save
          </Button>
          <Button look="quiet" onClick={onClose}>
            Cancel
          </Button>
        </div>
      </form>
    </Dialog>
  )
}

/** The dialog for the labels of an item on the list, on whatever screen it was asked for. */
export function Labelling() {
  const id = useLabelling()
  const { data } = useData<ItemsResponse>('/items')
  const item = data?.items.find((other) => other.id === id)
  if (!item) return null
  const { project, buyer } = item
  return (
    <LabelsDialog
      key={item.id}
      title="Project and buyer"
      name={itemTitle(item)}
      labels={{ project, buyer }}
      onSave={async (chosen) => {
        await labelItem(item.id, { project, buyer, ...chosen })
        // In the list it may stand under another project now, as a new row.
        keepFocus(document.querySelector(`[data-item="${item.id}"] .item-name`))
      }}
      onClose={() => chooseLabels(null)}
    />
  )
}

/** Shows only what has the chosen labels. */
export function FilterFields({ filter, onChange }: { filter: LabelFilter; onChange: (filter: LabelFilter) => void }) {
  const projects = useProjects()
  const known = filter.project === null || filter.project === 'none' || projects?.some(({ id }) => id === filter.project)
  return (
    <div className="label-filter" role="group" aria-label="Show only">
      <select
        className="input"
        aria-label="Project"
        value={filter.project ?? ''}
        onChange={({ target: { value } }) =>
          onChange({ ...filter, project: value === '' ? null : value === 'none' ? value : Number(value) })
        }
      >
        <option value="">All projects</option>
        <option value="none">No project</option>
        {projects?.map(({ id, name }) => (
          <option key={id} value={id}>
            {name}
          </option>
        ))}
        {!known && filter.project !== null && (
          <option value={filter.project}>{projects ? 'Deleted project' : 'One project'}</option>
        )}
      </select>
      <select
        className="input"
        aria-label="Buyer"
        value={filter.buyer ?? ''}
        onChange={({ target: { value } }) => onChange({ ...filter, buyer: (value || null) as Buyer | null })}
      >
        <option value="">All buyers</option>
        <option value="personal">{buyerNames.personal}</option>
        <option value="company">{buyerNames.company}</option>
      </select>
    </div>
  )
}
