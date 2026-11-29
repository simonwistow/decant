// Package decant models a personal wine collection.
//
// The model has three entities:
//
//   - A [Producer] makes wines.
//   - A [Wine] is one wine in one vintage, such as "Château Margaux 2015".
//     It corresponds to CellarTracker's iWine and to LWIN-11.
//   - A [Bottle] is one physical bottle that you own, or used to own. It has
//     a size, a location, purchase details, and a [Removal] once it has left
//     the cellar.
//
// A [Cellar] holds all three and keeps the references between them consistent.
// Six bottles of the same wine, bought on two dates and kept in three places,
// are one Wine and six Bottles.
//
// Removing a bottle (drinking it, gifting it, or just marking it gone) keeps
// its history. Deleting an entity erases it, which is meant for correcting
// mistakes.
//
// A Cellar is not safe for concurrent use.
package decant
