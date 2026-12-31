package app

import (
	"fmt"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"

	"douyin/internal/dy"
)

// nearbyPage is 同城, of the city picked in its top bar.
func (a *app) nearbyPage(c *dy.Client) *page {
	restart := func() dy.Pager[dy.Video] { return c.Nearby(a.dyCity.Code) }
	return &page{title: "同城", next: restart(), restart: restart}
}

// setDyCity makes city, the zero one for the IP address's, 同城's in every
// tab. The lists loaded, of another city, go.
func (a *app) setDyCity(city dy.City) {
	city.Initials = "" // settings.json has none
	if city == a.dyCity {
		return
	}
	a.dyCity = city
	pages := []*page{a.nearby}
	for _, list := range [][]*browserTab{a.browser.tabs, a.browser.closed} {
		for _, t := range list {
			if t != nil && t.short != nil && t.short.nearby != a.nearby {
				pages = append(pages, t.short.nearby)
			}
		}
	}
	for _, p := range pages {
		if p != nil {
			a.empty(p)
			p.refreshBack, p.refreshForward = nil, nil
		}
	}
	if len(a.pages) > 0 && a.nearby != nil && a.cur() == a.nearby {
		a.sheet, a.paused = nil, false
		a.fill()
	}
}

// dyCityMenu is 同城's city menu, its cities asked for as it first opens.
type dyCityMenu struct {
	open, loading bool
	query, msg    string
	cities        dy.Cities
}

func dyCityName(city dy.City) string {
	if uiEnglish.Load() && city.EN != "" {
		return city.EN
	}
	return city.Name
}

// findCities is the cities whose name has query, or whose pinyin, whole or in
// initials, starts with it.
func findCities(all []dy.City, query string) []dy.City {
	query = strings.ToLower(strings.TrimSpace(query))
	return slices.DeleteFunc(slices.Clone(all), func(x dy.City) bool {
		return !strings.Contains(x.Name, query) && !strings.HasPrefix(strings.ToLower(x.EN), query) && !strings.HasPrefix(strings.ToLower(x.Initials), query)
	})
}

func (a *app) openCityMenu() {
	m := &a.cityMenu
	m.open, m.query = !m.open, ""
	if !m.open || m.loading || len(m.cities.All) > 0 || a.c == nil {
		return
	}
	m.loading, m.msg = true, ""
	client := a.c
	go func() {
		cities, err := client.Cities()
		a.post(func() {
			m.loading, m.cities = false, cities
			if err != nil {
				m.msg = err.Error()
			}
		})
	}()
}

// cityPicker is 同城's city in the top bar, which opens its menu.
func (a *app) cityPicker(c *ui.Context) {
	m := &a.cityMenu
	name := tl("自动定位")
	if a.dyCity.Code != "" {
		name = dyCityName(a.dyCity)
	}
	b := ui.ButtonBase(c.Key("dy-city")).Row().Height(28).PaddingX(10).Gap(5).Radius(8).AlignItems(ui.Center).FocusRing(false).
		Label(tl("切换同城城市")).Tooltip(tl("切换同城城市")).Border(1, pal.hairline)
	b.Background(onOff(b.Hovered() || b.FocusVisible() || m.open, pal.press, pal.pillBg))
	b.Children(func() {
		ui.Icon(c, iconLocationPin).Size(13, 13).TextColor(pal.accent)
		ui.Text(c, rawStr(name)).FontSize(12.5).FontWeight(boldWeight(600)).TextColor(pal.text).SingleLine().MaxWidth(110)
		ui.Icon(c, iconChevronDown).Size(10, 10).TextColor(pal.muted)
	})
	if b.Clicked() {
		a.openCityMenu()
	}
	ui.PopoverBase(c.Key("dy-city-menu"), b, &m.open, func(panel ui.Element) {
		panel.Width(340).MarginTop(4).Padding(12).Gap(10).Radius(12).Background(pal.popover).
			Border(1, pal.popoverBd).Shadow(0, 10, 28, -6, pal.cardShadow).Role(ui.RoleDialog).Label(tl("切换同城城市"))
		pick := func(city dy.City) {
			m.open = false
			a.setDyCity(city)
		}
		pills := func(key string, cities []dy.City) {
			ui.Row(c.Key(key)).Wrap().Gap(6).Children(func() {
				for _, city := range cities {
					if a.biliPill(c, key+":"+city.Code, dyCityName(city), city.Code == a.dyCity.Code) {
						pick(city)
					}
				}
			})
		}
		heading := func(s string) {
			ui.Text(c, tl(s)).FontSize(12).FontWeight(boldWeight(600)).TextColor(pal.muted)
		}
		ui.Row(c).Height(32).PaddingX(10).Gap(6).Radius(8).AlignItems(ui.Center).
			Background(pal.searchTint).Border(1, pal.searchBorder).Children(func() {
			ui.Icon(c, iconSearch).Size(13, 13).TextColor(pal.faint)
			ui.TextInputBase(c.Key("dy-city-query"), &m.query).Grow(1).MinWidth(0).FontSize(13).
				Placeholder(tl("城市名或拼音")).Label(tl("搜索同城城市"))
		})
		if m.query == "" {
			auto := "自动定位"
			if here := m.cities.Here; here.Code != "" {
				auto = fmt.Sprintf("自动定位（%s）", dyCityName(here))
			}
			ui.Row(c).Children(func() {
				if a.biliPill(c, "dy-city-auto", auto, a.dyCity.Code == "") {
					pick(dy.City{})
				}
			})
		}
		found := findCities(m.cities.All, m.query)
		status := m.msg
		switch {
		case m.loading:
			status = "正在载入城市…"
		case len(m.cities.All) > 0 && len(found) == 0:
			status = "没有找到这个城市"
		}
		if status != "" {
			ui.Text(c, tl(status)).FontSize(12).TextColor(pal.muted).MaxLines(2)
		}
		if len(found) == 0 {
			return
		}
		ui.Scroll(c.Key("dy-cities")).Height(300).PaddingRight(barGutter).Gap(8).Children(func() {
			if m.query == "" {
				heading("热门城市")
				pills("dy-city-hot", m.cities.Hot)
				heading("全部城市")
			}
			pills("dy-city", found)
		})
	})
}
