import type { Room } from "../api";
import { capitalize, money, plural } from "../lib/format";
import { BedIcon, UsersIcon } from "./Icons";

interface Props {
  room: Room;
  nights: number;
  onSelect: (room: Room) => void;
}

/** The coloured "photo" area: a gradient and pattern per room type. */
export function RoomVisual({ room, compact = false }: { room: Room; compact?: boolean }) {
  return (
    <div className={`room-visual type-${room.type} ${compact ? "compact" : ""}`}>
      <div className="room-visual-art" aria-hidden="true">
        <BedIcon size={compact ? 40 : 64} strokeWidth={1.2} />
      </div>
      <span className="room-number">No. {room.number}</span>
    </div>
  );
}

export function RoomCard({ room, nights, onSelect }: Props) {
  const total = room.price_per_night_cents * nights;
  return (
    <article className="room-card" aria-label={`Room ${room.number}`}>
      <RoomVisual room={room} />
      <div className="room-card-body">
        <div className="room-card-head">
          <h3>{capitalize(room.type)} room</h3>
          <span className="chip chip-soft">
            <UsersIcon size={14} /> {plural(room.capacity, "guest")}
          </span>
        </div>
        {room.description && <p className="room-desc">{room.description}</p>}
        {room.amenities.length > 0 && (
          <ul className="amenities" aria-label="Amenities">
            {room.amenities.slice(0, 4).map((a) => <li key={a} className="chip">{a}</li>)}
            {room.amenities.length > 4 && <li className="chip chip-more">+{room.amenities.length - 4}</li>}
          </ul>
        )}
        <div className="room-card-foot">
          <div className="price">
            <span className="price-total">{money(total)}</span>
            <span className="price-sub">{money(room.price_per_night_cents)} × {plural(nights, "night")}</span>
          </div>
          <button className="btn btn-primary" onClick={() => onSelect(room)}>
            Book room {room.number}
          </button>
        </div>
      </div>
    </article>
  );
}

export function RoomCardSkeleton() {
  return (
    <div className="room-card skeleton" aria-hidden="true">
      <div className="room-visual shimmer" />
      <div className="room-card-body">
        <div className="line shimmer w-60" />
        <div className="line shimmer w-90" />
        <div className="line shimmer w-40" />
      </div>
    </div>
  );
}
