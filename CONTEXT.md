# Huginn glossary

Terms Huginn uses, and the Odin terms it deliberately does not know.

## Huginn terms

**Access credential**
The login a supplier authenticates and throttles: an Amadeus WSAP user and password, or an airline API key. The supplier's request budget belongs to the access credential. One access credential may reach several points of sale.

**Point of sale**
The identity a supplier sells as: an Amadeus office ID or an IATA number. Fares, negotiated deals and order ownership belong to the point of sale.

**Connection**
One point of sale on one supplier channel, reached through one access credential. Search results, offers, orders and supplier sessions belong to a Connection. Connections that share an access credential share its request budget. A Connection keeps the same ID when its credentials rotate. Several Owners may use the same Connection. For most direct airline NDC channels, one access credential has exactly one point of sale.

**Scope**
Who a request runs for: an Owner plus the Connections that request may use. Huginn receives a Scope on every call and never works out a Scope itself.

**Owner**
An opaque key that isolates stored offers and orders. Huginn compares Owners for equality and attaches no other meaning to them.

**Public price**
A fare the supplier publishes the same for every point of sale, as opposed to a private or corporate fare.

**Fare type**
Whether a fare component is published, private, corporate or unknown. Unknown means the supplier did not say, and is never guessed.

**Published fare**
A fare the airline files for general sale, the same for every point of sale.

**Private fare**
A fare the supplier offers only to one point of sale, such as an agency deal or a consolidator net fare. The point of sale unlocks it, with no code in the request.
_Avoid_: negotiated fare (used loosely for both private and corporate fares)

**Corporate fare**
A fare tied to the traveller's company. A corporate code sent with the search unlocks it.
_Avoid_: negotiated fare, corporate deal fare

**Corporate code**
The fields that identify a company's deal on one Connection, such as an Amadeus corporate ID, or an Air France-KLM corporate ID plus OSIN. The Connection's channel decides which fields exist.

**Net fare**
A private fare whose amount is what the agency pays, before its own margin. It must be marked up before a traveller sees it.

**Shared price**
A public price returned from a search made on another Connection. It is display-only: it has no offer ID and cannot be booked. It becomes an offer only through a live price on the caller's own Connection.

**Marketing carrier**
The airline whose code and flight number a segment is sold under. Every segment has one.

**Operating carrier**
The airline that actually flies a segment. It differs from the marketing carrier on codeshares and wet leases. It may be known only by name, with no airline code or flight number.

**Itinerary**
The flights an offer sells, identified segment by segment by marketing carrier, flight number, origin and local departure date. Offers from different Connections with the same itinerary sell the same flights. A codeshare sold under another flight number is another itinerary.

**Composed offer**
A full-trip offer an adapter builds from separately sold journey fares, because the supplier sells and prices by journey. Callers see it as any other offer.

**Fare component**
The fare one passenger type pays on one or more segments. It has its own fare basis, booking class, fare family and conditions, so an outbound Light fare and a return Flex fare are two fare components.

**Fare basis**
The supplier's code that identifies a fare, such as `YLOWFR`.

**Fare family**
The commercial name and code an airline gives a bundle of fare conditions and inclusions, such as Light, Classic or Flex.
_Avoid_: brand, branded fare, price class (supplier names for the same thing)

**Fare conditions**
What a fare allows: change, cancellation and no-show penalties, plus the supplier's rule text. A condition the supplier does not state is unknown, never allowed or not allowed.

**Selling currency**
The currency an offer is priced and paid in. Every amount in a price is in it, except an informational filed fare and penalty fees the supplier states in another currency.

**Filed fare**
A fare amount in the currency the airline filed it in, when that differs from the selling currency. Shown for information, never added to a total.

**Order item**
One priced part of an order, as the supplier records it. It is a flight item, a service item or a fee item, and it names the passengers and segments it covers. When the supplier keeps no items, as with a GDS PNR or an LCC booking, an order item is the smallest part the supplier can change or cancel on its own.

**Service**
An extra sold for a price: a seat, bag, meal or bundle.
_Avoid_: using it for the flight itself, as NDC does

**Inclusion**
An extra that comes free with a fare family or a bundle, such as a 23 kg bag in a Flex fare. It has no price, and it goes when the fare or bundle that grants it goes.
_Avoid_: included service (NDC's name)

**Fee**
A booking-level charge that is neither a fare nor a service, such as an LCC payment or admin fee.

**Order state**
Where an order is in its life, as far as an operation cares: no order yet (`shop`), booked but unpaid (`held`), or ticketed (`issued`).

**Service kind**
The type of a service: checked bag, cabin bag, seat, meal, bundle, sports equipment, pet, lounge, priority, fast track, or other. A service with no canonical kind is other and keeps its supplier name.

**Schedule change**
A change to a booked flight that the airline makes, such as a retimed or cancelled flight.
_Avoid_: OCN (Amadeus's name)

## Odin terms Huginn does not know

**Tenant**
A node in Odin's tree: platform, agency, sub-agency or corporate. Odin turns a tenant into a Scope before it calls Huginn.

**Agent**
A human travel agent working for an agency in Odin. Agents of the same agency usually share that agency's Connections. Not an automated or AI agent.

**Credential inheritance**
Odin's rule that a tenant without its own credentials uses its parent's. Resolved in Odin. Huginn only sees the resulting Connections.
