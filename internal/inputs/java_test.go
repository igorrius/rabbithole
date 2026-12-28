package inputs_test

import (
	"fmt"
	"testing"
)

const javaShop = `package shop;

@Entity
class Order {
    private Long id;
    private String name;
    private Status status;
    @ManyToOne private Customer customer;
    public void setName(String name) { this.name = name; }
}

@Entity class Customer { private String city; }

enum Status { NEW, PAID }

record NewOrder(@Size(max = 40) String name, @NotBlank String note, int count, Status status, Address address) {}
record Address(String city) {}

@Data @Builder class Draft { private String name; private String note; }

interface OrderRepository extends JpaRepository<Order, Long>, JpaSpecificationExecutor<Order> {
    List<Order> findByName(String name);
    @Query("select o from Order o where o.name = :name") List<Order> named(@Param("name") String name);
}

interface OrderMapper {
    @Select("SELECT * FROM orders WHERE name = #{name} ORDER BY ${sort}")
    List<Order> sorted(@Param("name") String name, @Param("sort") String sort);
    @Insert({"INSERT INTO orders (name)", "VALUES (#{name})"})
    void add(NewOrder order);
}

interface Mapping { Order toOrder(NewOrder from); }
`

func TestJava(t *testing.T) {
	const head = `
class Orders {
    private static final String LIST = "SELECT * FROM orders WHERE name = ?";
    private static final Map<String, String> COLUMNS = Map.of("name", "o.name");
    private final JdbcTemplate jdbc;
    private final NamedParameterJdbcTemplate named;
    private final OrderRepository orders;
    private final OrderMapper mapper;
    private final Mapping mapping;
    private EntityManager em;

    @PostMapping("/orders")
    public Object handle(`
	for _, x := range []example{
		{"text", "@RequestParam String sort) {\nreturn jdbc.query(\"SELECT * FROM orders ORDER BY \" + sort, new RowMapper());", []string{"sort > text of reads orders"}},
		{"format", "@RequestParam(\"q\") String name) {\nvar sql = String.format(\"SELECT * FROM orders WHERE name = '%s'\", name);\nreturn jdbc.queryForList(sql);", []string{"q > text of reads orders"}},
		{"put together", "@RequestParam(required = false) String name, String by) {\nStringBuilder sql = new StringBuilder(\"SELECT * FROM orders\");\nif (name != null) {\nsql.append(\" WHERE name = '\").append(name).append(\"'\");\n}\nsql.append(\" ORDER BY \" + by);\nreturn jdbc.queryForList(sql.toString());", []string{"name > text of reads orders | name != null (weak)", "by > text of reads orders"}},
		{"values", "@PathVariable String slug, @RequestParam String name) {\njdbc.queryForObject(LIST, mapperOf(), slug);\njdbc.update(\"INSERT INTO orders (name) VALUES (?)\", name);", []string{"slug > reads orders by address", "name > writes orders"}},
		{"named values", "@RequestParam String a, @RequestParam String b, @RequestParam String c) {\nvar p = new MapSqlParameterSource().addValue(\"a\", a);\np.addValue(\"b\", b);\nnamed.update(\"INSERT INTO orders (name, note) VALUES (:a, :b)\", p);\nnamed.update(\"UPDATE orders SET name = :c\", Map.of(\"c\", c));", []string{"a > writes orders", "b > writes orders", "c > writes orders"}},
		{"statement", "HttpServletRequest request, Connection conn) {\ntry (PreparedStatement ps = conn.prepareStatement(LIST)) {\nps.setString(1, request.getParameter(\"name\"));\nps.executeQuery();\n}\nconn.createStatement().executeQuery(\"SELECT * FROM orders WHERE name = '\" + request.getHeader(\"X-Name\") + \"'\");", []string{"name > reads orders", "X-Name > text of reads orders"}},
		{"kinds", "@RequestParam int limit, @RequestParam String n, @RequestParam Status status, @RequestParam String id) {\njdbc.queryForList(\"SELECT * FROM orders WHERE status = '\" + status + \"' AND id = '\" + UUID.fromString(id) + \"' LIMIT \" + limit + \" OFFSET \" + Integer.parseInt(n));", []string{"status (one of a list) > text of reads orders", "id (UUID) > text of reads orders", "limit (number) > text of reads orders", "n (number) > text of reads orders"}},
		{"chosen", "@RequestParam String sort) {\njdbc.queryForList(\"SELECT * FROM orders ORDER BY \" + COLUMNS.get(sort));", nil},
		{"allowed", "@RequestParam String sort) {\nif (!COLUMNS.containsKey(sort)) throw new IllegalArgumentException();\njdbc.queryForList(\"SELECT * FROM orders ORDER BY \" + sort);", []string{"sort > text of reads orders | COLUMNS.containsKey(sort)"}},
		{"body", "@Valid @RequestBody NewOrder in) {\njdbc.update(\"INSERT INTO orders VALUES (?, ?, ?, ?)\", in.name(), in.note(), in.count(), in.address().city());", []string{"name > writes orders | @Size(max = 40)", "note > writes orders | @NotBlank (weak)", "count (number) > writes orders", "address.city > writes orders"}},
		{"body nobody checks", "@RequestBody NewOrder in) {\njdbc.update(\"INSERT INTO orders VALUES (?)\", in.name());", []string{"name > writes orders"}},
		{"lombok", "@RequestBody Draft in) {\nvar d = Draft.builder().name(in.getName()).note(\"x\").build();\njdbc.update(\"INSERT INTO orders VALUES (?)\", d.getName());", []string{"name > writes orders"}},
		{"jpa", "@RequestParam String name, @RequestParam String by, @RequestParam String city) {\nem.createQuery(\"select o from Order o where o.name = :name order by \" + by, Order.class).setParameter(\"name\", name).setMaxResults(3).getResultList();\nOrder o = new Order();\no.setName(name);\nem.persist(o);\nCustomer c = em.find(Customer.class, 1L);\nc.setCity(city);\nem.flush();", []string{"by > text of reads order", "name > reads order", "name > writes Order", "city > writes Customer"}},
		{"repository", "@RequestParam String name, @RequestBody NewOrder in) {\norders.findByName(name);\norders.named(name);\norders.save(mapping.toOrder(in));\norders.findAll((root, q, cb) -> cb.equal(root.get(\"name\"), name));", []string{"name > reads Order", "name > reads order", "name > writes Order", "status (one of a list) > writes Order", "name > reads Order"}},
		{"record that was read", "@PathVariable Long id, @RequestParam String name) {\nreturn orders.findById(id).map(o -> { o.setName(name); return orders.save(o); }).orElseThrow();", []string{"id (number) > reads Order by address", "name > writes Order"}},
		{"mybatis", "@RequestParam String name, @RequestParam String sort, @RequestBody NewOrder in) {\nmapper.sorted(name, sort);\nmapper.add(in);", []string{"name > reads orders", "sort > text of reads orders", "name > writes orders"}},
		{"streams", "@RequestParam List<String> ids) {\nvar marks = ids.stream().map(i -> \"?\").collect(Collectors.joining(\",\"));\njdbc.queryForList(\"SELECT * FROM orders WHERE id IN (\" + marks + \")\", ids.toArray());\nvar all = ids.stream().map(i -> \"'\" + i + \"'\").collect(Collectors.joining(\",\"));\njdbc.queryForList(\"SELECT * FROM orders WHERE id IN (\" + all + \")\");", []string{"ids > reads orders", "ids > text of reads orders"}},
		{"not of the request", "Principal who, @AuthenticationPrincipal User user, Model model) {\njdbc.queryForList(LIST, who.getName(), user.getName());", nil},
		{"switch", "@RequestParam String sort) {\nString col = switch (sort) { case \"name\" -> \"o.name\"; default -> \"o.id\"; };\njdbc.queryForList(\"SELECT * FROM orders ORDER BY \" + col);", nil},
	} {
		t.Run(x.name, func(t *testing.T) {
			src := map[string]string{"A.java": javaShop + head + x.code + "\n    }\n}\n"}
			same(t, flowsOf(t, "java", "POST /orders", src), x.want)
		})
	}
}

func TestJavaThroughCalls(t *testing.T) {
	src := map[string]string{"A.java": javaShop + `
@Path("/orders")
class Orders {
    @Inject Service service;
    @POST
    public void handle(@QueryParam("sort") String sort, @Size(max = 9) @QueryParam("note") String note, NewOrder in) {
        service.list(sort);
        Search s = new Search();
        s.setNote(note);
        service.search(s);
        service.rename(1L, in.name());
    }
}
class Search { private String note; public String getNote() { return note; } public void setNote(String note) { this.note = note; } }
interface Service { void list(String sort); void search(Search s); void rename(Long id, String name); }
class ServiceImpl implements Service {
    private final JdbcTemplate jdbc;
    private final OrderRepository orders;
    ServiceImpl(JdbcTemplate jdbc, OrderRepository orders) { this.jdbc = jdbc; this.orders = orders; }
    public void list(String sort) { jdbc.queryForList("SELECT * FROM orders" + order(sort)); }
    private static String order(String by) { return by == null ? "" : " ORDER BY " + by; }
    public void search(Search s) { jdbc.queryForList("SELECT * FROM orders WHERE note = ?", s.getNote()); }
    @Transactional public void rename(Long id, String name) {
        Order o = orders.findById(id).orElseThrow();
        o.setName(name);
    }
}
`}
	same(t, flowsOf(t, "java", "POST /orders", src), []string{"sort > text of reads orders | by == null (weak)", "note > reads orders | @Size(max = 9)", "name > writes Order"})
}

// One of many handlers behind an interface gets a value, and nobody says which.
func TestJavaManyImplementations(t *testing.T) {
	for _, x := range []struct {
		many int
		want []string
	}{{2, []string{"name > writes Order"}}, {9, nil}} {
		code := javaShop + `
@RestController
class Orders {
    private final Handler handler;
    @PostMapping("/orders")
    public void handle(@RequestParam String name) { handler.accept(name); }
}
interface Handler { void accept(String name); }
class Saves implements Handler {
    private final OrderRepository orders;
    public void accept(String name) { Order o = new Order(); o.setName(name); orders.save(o); }
}
`
		for i := range x.many - 1 {
			code += fmt.Sprintf("class Other%d implements Handler { public void accept(String name) { } }\n", i)
		}
		same(t, flowsOf(t, "java", "POST /orders", map[string]string{"A.java": code}), x.want)
	}
}

// A constructor returns nothing, but what it has put into the object is there each time.
func TestJavaConstructorsAgain(t *testing.T) {
	src := map[string]string{"A.java": javaShop + `
@RestController
class Orders {
    @PostMapping("/orders")
    public void handle(@RequestParam String a, @RequestParam String b) {
        new Lists("orders").find(a);
        new Lists("orders").find(b);
    }
}
class Lists {
    private final String table;
    private JdbcTemplate jdbc;
    Lists(String table) { this.table = table; }
    void find(String name) { jdbc.queryForList("SELECT * FROM " + table + " WHERE name = ?", name); }
}
`}
	same(t, flowsOf(t, "java", "POST /orders", src), []string{"a > reads orders", "b > reads orders"})
}
