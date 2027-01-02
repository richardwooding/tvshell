// The published widgets shown in the gallery. To add one, add an entry here
// (and an image in src/assets/widgets/ or public/media/ if you have one).
import type { ImageMetadata } from "astro";
import airquality from "../assets/widgets/airquality.png";
import art from "../assets/widgets/art.png";
import calendar from "../assets/widgets/calendar.png";
import countdown from "../assets/widgets/countdown.png";
import daily from "../assets/widgets/daily.png";
import feed from "../assets/widgets/feed.png";
import forecast from "../assets/widgets/forecast.png";
import onthisday from "../assets/widgets/onthisday.png";
import photos from "../assets/widgets/photos.png";
import weather from "../assets/widgets/weather.png";
import wifi from "../assets/widgets/wifi.png";
import worldclock from "../assets/widgets/worldclock.png";

export interface Widget {
  name: string;
  repo: string; // owner/repo: what you type on the admin's Widgets tab
  description: string;
  image?: ImageMetadata;
  animated?: string; // a GIF in public/media, kept as-is so it moves
  category: "Everyday" | "Calm and ambient" | "For guests" | "Personal";
}

export const widgets: Widget[] = [
  { name: "Weather", repo: "richardwooding/tvshell-widget-weather", category: "Everyday", image: weather,
    description: "The temperature and conditions where you live, right now." },
  { name: "Forecast", repo: "richardwooding/tvshell-widget-forecast", category: "Everyday", image: forecast,
    description: "Today's weather and the next few days at a glance." },
  { name: "World clocks", repo: "richardwooding/tvshell-widget-worldclock", category: "Everyday", image: worldclock,
    description: "The time for family and friends in other places, side by side." },
  { name: "Feed", repo: "richardwooding/tvshell-widget-feed", category: "Everyday", image: feed,
    description: "Headlines from any news site or blog with an RSS, Atom or JSON feed." },
  { name: "Air quality and UV", repo: "richardwooding/tvshell-widget-airquality", category: "Everyday", image: airquality,
    description: "The air quality index and today's UV index, hour by hour." },
  { name: "Calendar", repo: "richardwooding/tvshell-widget-calendar", category: "Personal", image: calendar,
    description: "What's coming up, from the private calendar links of Google, iCloud or Outlook." },
  { name: "Countdown", repo: "richardwooding/tvshell-widget-countdown", category: "Personal", image: countdown,
    description: "Days until the holiday, the birthday or the big match (or since it)." },
  { name: "Photo frame", repo: "richardwooding/tvshell-widget-photos", category: "Personal", image: photos,
    description: "A slideshow of your pictures, from image links or photo feeds." },
  { name: "Aquarium", repo: "richardwooding/tvshell-widget-aquarium", category: "Calm and ambient", animated: "media/aquarium.gif",
    description: "A calm animated fish tank, with bubbles and swaying seaweed." },
  { name: "Fireplace", repo: "richardwooding/tvshell-widget-fireplace", category: "Calm and ambient", animated: "media/fireplace.gif",
    description: "A crackling fire in a brick or stone fireplace, or on its own." },
  { name: "Birdfeeder", repo: "richardwooding/tvshell-widget-birdfeeder", category: "Calm and ambient", animated: "media/birdfeeder.gif",
    description: "Garden birds from South Africa, Europe or North America visit a swaying seed feeder." },
  { name: "Slow art", repo: "richardwooding/tvshell-widget-art", category: "Calm and ambient", image: art,
    description: "A public-domain painting from the Cleveland Museum of Art, changing every few minutes." },
  { name: "On this day", repo: "richardwooding/tvshell-widget-onthisday", category: "Calm and ambient", image: onthisday,
    description: "What happened on today's date in history, from Wikipedia, with a picture." },
  { name: "Word, quote or fact of the day", repo: "richardwooding/tvshell-widget-daily", category: "Calm and ambient", image: daily,
    description: "A new word, quote and fact every day. Works without the internet." },
  { name: "Wi-Fi QR code", repo: "richardwooding/tvshell-widget-wifi", category: "For guests", image: wifi,
    description: "A code guests point their phone at to join your Wi-Fi, no password spelling needed." },
];
