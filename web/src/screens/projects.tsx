import { type FormEvent, useState } from 'react'
import { Link } from 'react-router'
import { addProject, deleteProject, renameProject } from '../api/actions.ts'
import { store, useData } from '../api/cache.ts'
import type { Costs, ProjectRef, ProjectsResponse, Split } from '../api/types.ts'
import { count, formatDkk } from '../lib/format.ts'
import { keepFocus } from '../lib/focus.ts'
import { byName, filterQuery } from '../lib/labels.ts'
import { Empty, LoadError, Loading, Note, PageHead, Price, Skeleton, StaleNote } from '../ui/bits.tsx'
import { Button, IconButton } from '../ui/button.tsx'
import { ConfirmDialog, Dialog } from '../ui/dialog.tsx'
import { Field, TextInput } from '../ui/field.tsx'
import { toast, toastError } from '../ui/toast.ts'

const sumOf = (splits: Split[]): Split => ({
  personalDkk: splits.reduce((sum, split) => sum + split.personalDkk, 0),
  companyDkk: splits.reduce((sum, split) => sum + split.companyDkk, 0),
})

export function ProjectsScreen() {
  const { data, error, at } = useData<ProjectsResponse>('/projects')
  const retry = () => void store.fetch('/projects')
  const [adding, setAdding] = useState(false)
  const all = data && [...data.projects, data.none]
  const used = all?.some(({ boughtCount, listCount }) => boughtCount + listCount > 0)

  return (
    <div className="reading">
      <PageHead title="Projects">
        <Button size="small" icon="plus" writes onClick={() => setAdding(true)}>
          New project
        </Button>
      </PageHead>
      <StaleNote error={data ? error : null} at={at} retry={retry} />
      {data && all ? (
        <>
          {used && (
            <section className="sheet project project-totals" aria-labelledby="all-projects">
              <h2 id="all-projects">Everything</h2>
              <dl className="project-costs">
                <Cost label="Bought" split={sumOf(all.map(({ spent }) => spent))} />
                <Cost label="Shipping paid" split={data.shipping} />
                <Cost label="Still on the list" split={sumOf(all.map(({ planned }) => planned))} />
              </dl>
              <p className="project-note">
                With VAT. What is still on the list counts at its best price now, before shipping. Shipping is not
                divided between projects, because one order can be for several.
              </p>
            </section>
          )}
          {data.projects.length === 0 && (
            <Empty title="No projects yet">
              Give what you buy a project, and see here what each one costs. You can also make a project while choosing
              one for an item.
            </Empty>
          )}
          {used || data.projects.length > 0 ? (
            <ul className="projects">
              {data.projects.toSorted(byName).map((project) => (
                <ProjectCard key={project.id} project={project} costs={project} />
              ))}
              {data.none.boughtCount + data.none.listCount > 0 && <ProjectCard project={null} costs={data.none} />}
            </ul>
          ) : null}
        </>
      ) : error ? (
        <LoadError error={error} retry={retry} what="the projects" />
      ) : (
        <ProjectsSkeleton />
      )}
      {adding && <NameDialog onClose={() => setAdding(false)} />}
    </div>
  )
}

function ProjectCard({ project, costs }: { project: ProjectRef | null; costs: Costs }) {
  const [dialog, setDialog] = useState<'rename' | 'delete' | null>(null)
  const name = project?.name ?? 'No project'
  const query = filterQuery({ project: project?.id ?? 'none', buyer: null })
  const remove = async () => {
    if (!project) return
    setDialog(null)
    keepFocus()
    try {
      await deleteProject(project.id)
      toast(`Deleted the project ${name}.`)
    } catch (error) {
      toastError(error)
    }
  }
  return (
    <li className="sheet project">
      <div className="project-head">
        <h2>{name}</h2>
        {project && (
          <div className="project-actions">
            <IconButton icon="edit" label={`Rename ${name}`} writes onClick={() => setDialog('rename')} />
            <IconButton icon="trash" label={`Delete ${name}`} writes onClick={() => setDialog('delete')} />
          </div>
        )}
      </div>
      <dl className="project-costs">
        <Cost label="Bought" split={costs.spent}>
          {costs.boughtCount > 0 && (
            <Link className="link" to={`/history${query}`}>
              {count(costs.boughtCount, 'item')}
              <span className="hidden"> bought: {name}</span>
            </Link>
          )}
        </Cost>
        <Cost label="Still on the list" split={costs.planned}>
          {costs.listCount > 0 && (
            <Link className="link" to={`/${query}`}>
              {count(costs.listCount, 'item')}
              <span className="hidden"> on the list: {name}</span>
            </Link>
          )}
          {costs.unpricedCount > 0 && (
            <span className="estimate">{count(costs.unpricedCount, 'item')} without a price not counted</span>
          )}
        </Cost>
      </dl>
      {dialog === 'rename' && project && <NameDialog project={project} onClose={() => setDialog(null)} />}
      {dialog === 'delete' && (
        <ConfirmDialog
          title="Delete this project?"
          confirm="Delete"
          onConfirm={() => void remove()}
          onClose={() => setDialog(null)}
        >
          {costs.boughtCount + costs.listCount > 0
            ? `What is on the list or was bought for ${name} stays, but without a project. This can't be undone.`
            : `Nothing uses ${name} yet.`}
        </ConfirmDialog>
      )}
    </li>
  )
}

function Cost({ label, split, children }: { label: string; split: Split; children?: React.ReactNode }) {
  const { personalDkk, companyDkk } = split
  return (
    <div>
      <dt>{label}</dt>
      <dd>
        <Price dkk={personalDkk + companyDkk} />
        {companyDkk > 0 && (
          <span className="project-split">
            {personalDkk > 0 && <span>Personal {formatDkk(personalDkk)}</span>}
            <span>Company {personalDkk > 0 ? formatDkk(companyDkk) : 'only'}</span>
          </span>
        )}
        {children && <span className="project-split">{children}</span>}
      </dd>
    </div>
  )
}

/** Makes a project, or gives one another name. */
function NameDialog({ project, onClose }: { project?: ProjectRef; onClose: () => void }) {
  const [name, setName] = useState(project?.name ?? '')
  const [error, setError] = useState<string | null>(null)
  const [failure, setFailure] = useState<string | null>(null)
  const [busy, setBusy] = useState(false)
  const submit = async (event: FormEvent) => {
    event.preventDefault()
    if (!name.trim()) {
      setError('Give it a name.')
      return
    }
    setBusy(true)
    setFailure(null)
    try {
      await (project ? renameProject(project.id, name) : addProject(name))
      onClose()
    } catch (cause) {
      setBusy(false)
      setFailure((cause as Error).message)
    }
  }
  return (
    <Dialog title={project ? 'Rename project' : 'New project'} onClose={onClose}>
      <form className="form" onSubmit={(event) => void submit(event)} noValidate>
        <Field label="Name" error={error}>
          <TextInput
            value={name}
            onChange={(value) => {
              setName(value)
              setError(null)
            }}
            autoComplete="off"
            maxLength={60}
          />
        </Field>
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

function ProjectsSkeleton() {
  return (
    <Loading label="the projects">
      <div className="projects">
        {[55, 40, 48].map((width) => (
          <div className="sheet project" key={width}>
            <Skeleton width={`${width}%`} height={20} />
            <div className="project-costs">
              <Skeleton width={120} height={36} />
              <Skeleton width={120} height={36} />
            </div>
          </div>
        ))}
      </div>
    </Loading>
  )
}
