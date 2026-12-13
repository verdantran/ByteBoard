"""A message sent from the dashboard: shown still if it fits, otherwise
scrolled across once from the right edge until it has gone."""

load("render.star", "render")

def main(config):
    text = config.get("text", "")
    color = config.get("color", "#FFFFFF")
    return render.Root(
        delay = 40,
        show_full_animation = True,
        child = render.Box(
            child = render.Marquee(
                width = 64,
                offset_start = 64,
                offset_end = 64,
                align = "center",
                child = render.Text(content = text, font = "6x13", color = color),
            ),
        ),
    )
