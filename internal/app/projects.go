package app

import (
	"context"
	"slices"
	"strings"

	"github.com/Marcowich0/Shopcom/internal/store"
)

const maxProject = 60

// ProjectRef names the project of an item.
type ProjectRef struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

// Split is an amount by who pays it.
type Split struct {
	PersonalDKK int64 `json:"personalDkk"`
	CompanyDKK  int64 `json:"companyDkk"`
}

func (s *Split) add(buyer string, dkk int64) {
	if buyer == store.Company {
		s.CompanyDKK += dkk
	} else {
		s.PersonalDKK += dkk
	}
}

// Costs is what was bought for a project, and what is still on the list for it at the
// best price known. Shipping is not in it, since an order can be for several projects.
type Costs struct {
	Spent         Split `json:"spent"`
	Planned       Split `json:"planned"`
	BoughtCount   int   `json:"boughtCount"`
	ListCount     int   `json:"listCount"`
	UnpricedCount int   `json:"unpricedCount"` // on the list, but not in Planned
}

// Project is a project with its costs.
type Project struct {
	ProjectRef
	Costs
}

// Projects is the overview of all projects.
type Projects struct {
	Projects []Project `json:"projects"` // by name
	None     Costs     `json:"none"`     // without a project
	Shipping Split     `json:"shipping"` // paid for all purchases
}

// Projects returns what every project costs.
func (a *App) Projects(ctx context.Context) (Projects, error) {
	out := Projects{Projects: []Project{}}
	err := a.Store.View(ctx, func(tx *store.Tx) error {
		ps, err := tx.Projects()
		if err != nil {
			return err
		}
		l, err := a.load(tx)
		if err != nil {
			return err
		}
		purchases, err := tx.Purchases()
		if err != nil {
			return err
		}
		costs := map[int64]*Costs{0: &out.None}
		for _, p := range ps {
			costs[p.ID] = &Costs{}
		}
		for _, i := range l.items {
			c := costs[i.ProjectID]
			c.ListCount++
			if best := l.summary(i).Best; best != nil {
				c.Planned.add(i.Buyer, best.PriceDKK*i.Quantity)
			} else {
				c.UnpricedCount++
			}
		}
		for _, p := range purchases {
			out.Shipping.add(p.Buyer, p.Shipping)
			for _, ln := range p.Lines {
				c := costs[ln.ProjectID]
				c.BoughtCount++
				c.Spent.add(p.Buyer, ln.UnitPrice*ln.Quantity)
			}
		}
		for _, p := range ps {
			out.Projects = append(out.Projects, Project{ProjectRef{p.ID, p.Name}, *costs[p.ID]})
		}
		return nil
	})
	slices.SortStableFunc(out.Projects, func(a, b Project) int { return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)) })
	return out, err
}

func projectName(s string) (string, error) {
	s = strings.Join(strings.Fields(strings.ToValidUTF8(s, "")), " ")
	switch {
	case s == "":
		return "", invalid("A project needs a name.")
	case len([]rune(s)) > maxProject:
		return "", invalid("The name of a project can be at most %d characters.", maxProject)
	}
	return line(s, maxProject), nil
}

// named returns the project with a name, whatever its capitals.
func named(tx *store.Tx, name string) (p store.Project, found bool, err error) {
	ps, err := tx.Projects()
	n := slices.IndexFunc(ps, func(p store.Project) bool { return strings.EqualFold(p.Name, name) })
	if err != nil || n < 0 {
		return p, false, err
	}
	return ps[n], true, nil
}

// AddProject makes a project. If there is one with that name, created is false and that
// one is returned.
func (a *App) AddProject(ctx context.Context, name string) (p ProjectRef, created bool, err error) {
	if name, err = projectName(name); err != nil {
		return p, false, err
	}
	err = a.Store.Update(ctx, func(tx *store.Tx) error {
		known, found, err := named(tx, name)
		if err != nil {
			return err
		}
		if found {
			p = ProjectRef{known.ID, known.Name}
			return nil
		}
		created = true
		id, err := tx.AddProject(store.Project{Name: name, CreatedAt: a.now()})
		p = ProjectRef{id, name}
		return err
	})
	return p, created && err == nil, err
}

// RenameProject changes the name of a project.
func (a *App) RenameProject(ctx context.Context, id int64, name string) (ProjectRef, error) {
	name, err := projectName(name)
	if err != nil {
		return ProjectRef{}, err
	}
	err = a.Store.Update(ctx, func(tx *store.Tx) error {
		other, found, err := named(tx, name)
		if err != nil {
			return err
		}
		if found && other.ID != id {
			return &Error{CodeConflict, "There is already a project called " + other.Name + "."}
		}
		return tx.RenameProject(id, name)
	})
	return ProjectRef{id, name}, missing("The project", err)
}

// DeleteProject removes a project. What was bought or is on the list for it stays.
func (a *App) DeleteProject(ctx context.Context, id int64) error {
	return missing("The project", a.Store.Update(ctx, func(tx *store.Tx) error { return tx.DeleteProject(id) }))
}

func buyer(s string) (string, error) {
	if s != store.Personal && s != store.Company {
		return "", invalid("The buyer must be personal or company.")
	}
	return s, nil
}

// checkProject reports an error if there is no project id. 0 stands for none.
func checkProject(tx *store.Tx, id int64) error {
	if id == 0 {
		return nil
	}
	ps, err := tx.Projects()
	if err == nil && !slices.ContainsFunc(ps, func(p store.Project) bool { return p.ID == id }) {
		err = invalid("The project no longer exists.")
	}
	return err
}

// projectRefs returns the projects by ID, as they are shown with an item.
func projectRefs(tx *store.Tx) (map[int64]*ProjectRef, error) {
	ps, err := tx.Projects()
	refs := map[int64]*ProjectRef{}
	for _, p := range ps {
		refs[p.ID] = &ProjectRef{p.ID, p.Name}
	}
	return refs, err
}
